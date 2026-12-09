package neutral

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
	"unicode"

	events "github.com/mercadoalex/titanops/shared/titanops-events"
)

// Emitter sends one neutral event somewhere. Implementations must run encode first, so that
// no event leaves without events.Check and the trust guard.
type Emitter interface {
	Emit(ctx context.Context, e events.Event) error
}

// Limits of the HTTP emitter.
const (
	// MaxTokenFileBytes is the largest token file the HTTP emitter reads.
	MaxTokenFileBytes = 4096
	// MaxResponseBytes is how much of a response body is read, then discarded.
	MaxResponseBytes = 4096
	// RequestTimeout bounds one HTTP request.
	RequestTimeout = 5 * time.Second
)

// encode is the gate every emitter passes an event through. It refuses a trust level other
// than unauthenticated, runs events.Check with the current clock (which includes the secret
// screen) and returns the CloudEvents JSON, bounded by events.MaxCloudEventBytes.
func encode(e events.Event) ([]byte, error) {
	if e.TrustLevel != events.TrustUnauthenticated {
		return nil, errors.New("neutral: refusing to emit an event whose trust_level is not unauthenticated")
	}
	if err := events.Check(e, events.Options{}); err != nil {
		return nil, err
	}
	b, err := events.MarshalCloudEvent(e)
	if err != nil {
		return nil, err
	}
	if len(b) > events.MaxCloudEventBytes {
		return nil, errors.New("neutral: encoded event is too large")
	}
	return b, nil
}

// Nop discards events. It is the default emitter.
type Nop struct{}

// Emit does nothing.
func (Nop) Emit(context.Context, events.Event) error { return nil }

// Log is the dry-run emitter: it writes one CloudEvents JSON line per event to a writer.
// It makes no network call.
type Log struct {
	mu sync.Mutex
	w  io.Writer
}

// NewLog returns a dry-run emitter that writes to w.
func NewLog(w io.Writer) *Log { return &Log{w: w} }

// Emit writes the event as one line.
func (l *Log) Emit(_ context.Context, e events.Event) error {
	b, err := encode(e)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	l.mu.Lock()
	defer l.mu.Unlock()
	_, err = l.w.Write(b)
	return err
}

// HTTP posts events as CloudEvents structured-mode JSON with a bearer token.
type HTTP struct {
	url       string
	tokenFile string
	client    *http.Client
}

// NewHTTP validates the URL and returns an HTTP emitter. The URL must be https, or http with a
// loopback host, and carry no credentials. The token file is read at each send, so rotation works.
// A request never follows a redirect and never goes through a proxy.
func NewHTTP(rawURL, tokenFile string) (*HTTP, error) {
	if err := checkURL(rawURL); err != nil {
		return nil, err
	}
	if tokenFile == "" {
		return nil, errors.New("neutral: a token file is required, the emitter never sends without a token")
	}
	return &HTTP{
		url:       rawURL,
		tokenFile: tokenFile,
		client: &http.Client{
			Timeout:       RequestTimeout,
			Transport:     &http.Transport{Proxy: nil},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

func checkURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.Hostname() == "" {
		return errors.New("neutral: TITANOPS_EVENTS_URL is not a valid absolute URL")
	}
	if u.User != nil {
		return errors.New("neutral: TITANOPS_EVENTS_URL must not contain credentials")
	}
	switch u.Scheme {
	case "https":
		return nil
	case "http":
		if isLoopbackHost(u.Hostname()) {
			return nil
		}
		return errors.New("neutral: TITANOPS_EVENTS_URL must use https unless the host is loopback")
	}
	return errors.New("neutral: TITANOPS_EVENTS_URL must use https unless the host is loopback")
}

func isLoopbackHost(h string) bool {
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

// readToken reads the bearer token. It fails on an unreadable, oversize or empty file and on
// control, space or non-ASCII characters. The error never contains the token.
func readToken(path string) (string, error) {
	f, err := os.Open(path) //nolint:gosec // path comes from operator configuration
	if err != nil {
		return "", errors.New("neutral: token file is not readable")
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, MaxTokenFileBytes+1))
	if err != nil {
		return "", errors.New("neutral: token file is not readable")
	}
	if len(b) > MaxTokenFileBytes {
		return "", fmt.Errorf("neutral: token file is larger than %d bytes", MaxTokenFileBytes)
	}
	tok := strings.TrimSpace(string(b))
	if tok == "" {
		return "", errors.New("neutral: token file is empty")
	}
	for _, r := range tok {
		if unicode.IsControl(r) || unicode.IsSpace(r) || r > unicode.MaxASCII {
			return "", errors.New("neutral: token file contains invalid characters")
		}
	}
	return tok, nil
}

// Emit sends the event. Without a valid token nothing is sent.
func (h *HTTP) Emit(ctx context.Context, e events.Event) error {
	body, err := encode(e)
	if err != nil {
		return err
	}
	tok, err := readToken(h.tokenFile)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, RequestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.url, bytes.NewReader(body))
	if err != nil {
		return errors.New("neutral: could not build the request")
	}
	req.Header.Set("Content-Type", events.CloudEventsContentType)
	req.Header.Set("Authorization", "Bearer "+tok)
	resp, err := h.client.Do(req)
	if err != nil {
		// url.Error carries the URL; report only the cause class.
		var ue *url.Error
		if errors.As(err, &ue) && ue.Timeout() {
			return errors.New("neutral: request timed out")
		}
		return errors.New("neutral: request failed")
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, MaxResponseBytes))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("neutral: receiver answered HTTP %d", resp.StatusCode)
	}
	return nil
}
