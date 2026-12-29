package neutral

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"log"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"google.golang.org/grpc/status"

	"github.com/mercadoalex/titanops/shared/titanops-agentchannel/client"
	events "github.com/mercadoalex/titanops/shared/titanops-events"
)

// Environment variables of the grpc mode (the authenticated agent channel of the TitanOps core).
const (
	EnvGRPCAddress    = "TITANOPS_EVENTS_GRPC_ADDRESS"
	EnvGRPCServerName = "TITANOPS_EVENTS_GRPC_SERVER_NAME"
	EnvGRPCCertFile   = "TITANOPS_EVENTS_GRPC_CERT_FILE"
	EnvGRPCKeyFile    = "TITANOPS_EVENTS_GRPC_KEY_FILE"
	EnvGRPCCAFile     = "TITANOPS_EVENTS_GRPC_CA_FILE"
)

// ModeGRPC sends events to the TitanOps agent channel over gRPC with mutual TLS 1.3.
const ModeGRPC = "grpc"

// Retry and reconnect policy of the grpc emitter.
const (
	// GRPCMaxAttempts is the number of sends of one event, including the first.
	GRPCMaxAttempts = 3
	// grpcRetryBase and grpcRetryCap bound the full-jitter backoff between attempts of one event.
	grpcRetryBase = 500 * time.Millisecond
	grpcRetryCap  = 5 * time.Second
	// grpcGateBase and grpcGateCap bound the connection-level backoff after a stream error.
	grpcGateBase = time.Second
	grpcGateCap  = time.Minute
	// maxPEMFileBytes bounds the files read at startup.
	maxPEMFileBytes = 1 << 20
)

// sender is the part of the reference agent channel client that the emitter uses.
type sender interface {
	Send(ctx context.Context, ev events.Event) (client.Result, error)
	Close() error
}

// GRPCConfig is the configuration of the grpc emitter. Every field is required.
type GRPCConfig struct {
	Address, ServerName, CertFile, KeyFile, CAFile string
}

// GRPC sends events to the TitanOps core over the agent channel. The channel authenticates
// this process by its client certificate; the core sets source.module and trust_level itself.
// Events are checked with encode first, so nothing leaves without events.Check.
type GRPC struct {
	c        sender
	attempts int
	base     time.Duration // retry backoff base
	cap      time.Duration // retry backoff cap
	gateBase time.Duration
	gateCap  time.Duration
	now      func() time.Time
	jitter   func() float64 // uniform in [0,1)

	mu       sync.Mutex
	failures int       // consecutive stream failures
	notAfter time.Time // fail fast until this time
	rejects  map[string]uint64
}

// proxyFor reports whether the environment would route a connection to address through a
// proxy. It is a variable so that tests can replace the environment lookup.
var proxyFor = func(address string) bool {
	u, err := http.ProxyFromEnvironment(&http.Request{URL: &url.URL{Scheme: "https", Host: address}})
	return err != nil || u != nil
}

// NewGRPC validates the configuration and dials the agent channel client. It does not connect.
// The error names the variable that is wrong and never a value or a path.
func NewGRPC(cfg GRPCConfig) (*GRPC, error) {
	if err := checkGRPCConfig(cfg); err != nil {
		return nil, err
	}
	c, err := client.Dial(client.Config{
		Address: cfg.Address, ServerName: cfg.ServerName,
		CertFile: cfg.CertFile, KeyFile: cfg.KeyFile, CAFile: cfg.CAFile,
	})
	if err != nil {
		return nil, errors.New("neutral: the agent channel client could not be created from the TITANOPS_EVENTS_GRPC_* settings")
	}
	return newGRPC(c), nil
}

func newGRPC(c sender) *GRPC {
	return &GRPC{
		c: c, attempts: GRPCMaxAttempts, base: grpcRetryBase, cap: grpcRetryCap,
		gateBase: grpcGateBase, gateCap: grpcGateCap, now: time.Now, jitter: rand.Float64,
		rejects: map[string]uint64{},
	}
}

func checkGRPCConfig(cfg GRPCConfig) error {
	for _, f := range []struct{ name, v string }{
		{EnvGRPCAddress, cfg.Address}, {EnvGRPCServerName, cfg.ServerName},
		{EnvGRPCCertFile, cfg.CertFile}, {EnvGRPCKeyFile, cfg.KeyFile}, {EnvGRPCCAFile, cfg.CAFile},
	} {
		if strings.TrimSpace(f.v) == "" {
			return fmt.Errorf("neutral: %s is required in grpc mode", f.name)
		}
	}
	host, port, err := net.SplitHostPort(cfg.Address)
	if err != nil || host == "" || port == "" || strings.Contains(cfg.Address, "://") {
		return fmt.Errorf("neutral: %s must be host:port", EnvGRPCAddress)
	}
	if strings.ContainsAny(cfg.ServerName, " /:@") || strings.TrimSpace(cfg.ServerName) != cfg.ServerName {
		return fmt.Errorf("neutral: %s must be a DNS name", EnvGRPCServerName)
	}
	if proxyFor(cfg.Address) {
		// The reference client cannot disable grpc-go's proxy support. The tunnel would still
		// carry end-to-end mTLS, but in-cluster traffic should not go through a proxy.
		return errors.New("neutral: HTTPS_PROXY/HTTP_PROXY would route the agent channel through a proxy: add the address of " + EnvGRPCAddress + " to NO_PROXY")
	}
	caPEM, err := readBounded(cfg.CAFile)
	if err != nil {
		return fmt.Errorf("neutral: %s is not readable", EnvGRPCCAFile)
	}
	if !x509.NewCertPool().AppendCertsFromPEM(caPEM) {
		return fmt.Errorf("neutral: %s has no certificate", EnvGRPCCAFile)
	}
	if _, err := readBounded(cfg.CertFile); err != nil {
		return fmt.Errorf("neutral: %s is not readable", EnvGRPCCertFile)
	}
	if _, err := readBounded(cfg.KeyFile); err != nil {
		return fmt.Errorf("neutral: %s is not readable", EnvGRPCKeyFile)
	}
	if _, err := tls.LoadX509KeyPair(cfg.CertFile, cfg.KeyFile); err != nil {
		return fmt.Errorf("neutral: %s and %s are not a valid certificate and key pair", EnvGRPCCertFile, EnvGRPCKeyFile)
	}
	if fi, err := os.Stat(cfg.KeyFile); err == nil && fi.Mode().Perm()&0o004 != 0 {
		// A warning only: Kubernetes secret mounts are often 0644 and must keep working.
		log.Printf("[WARN] neutral: the file named by %s is world readable", EnvGRPCKeyFile)
	}
	return nil
}

func readBounded(path string) ([]byte, error) {
	f, err := os.Open(path) //nolint:gosec // path comes from operator configuration
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, maxPEMFileBytes+1))
	if err != nil || len(b) == 0 || len(b) > maxPEMFileBytes {
		return nil, errors.New("unreadable, empty or too large")
	}
	return b, nil
}

// Close closes the client, its stream and its connection.
func (g *GRPC) Close() error { return g.c.Close() }

// Rejects returns how many events the core rejected permanently, by stable reason code.
func (g *GRPC) Rejects() map[string]uint64 {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := make(map[string]uint64, len(g.rejects))
	for k, v := range g.rejects {
		out[k] = v
	}
	return out
}

var errBackoff = errors.New("neutral: the core is unreachable, backing off before the next attempt")

// PermanentError is a reject that retrying cannot change.
type PermanentError struct{ Reason string }

func (e *PermanentError) Error() string { return "neutral: the core rejected the event: " + e.Reason }

// Emit sends the event, up to GRPCMaxAttempts times with the same event id. Accepted and
// DUPLICATE count as success. A reject other than RATE_LIMITED, OVERLOADED and UNAVAILABLE is
// permanent and is never retried. After a stream error, calls fail fast until the gate opens.
func (g *GRPC) Emit(ctx context.Context, e events.Event) error {
	if _, err := encode(e); err != nil {
		return err
	}
	if g.gateClosed() {
		return errBackoff
	}
	var last error
	for attempt := 1; attempt <= g.attempts; attempt++ {
		if attempt > 1 {
			if err := g.sleep(ctx, attempt-1); err != nil {
				return err
			}
		}
		res, err := g.c.Send(ctx, e)
		if err != nil {
			if ctx.Err() != nil {
				if errors.Is(ctx.Err(), context.DeadlineExceeded) {
					g.fail()
				}
				return ctx.Err()
			}
			g.fail()
			last = streamError(err)
			continue
		}
		g.ok()
		switch {
		case res.Accepted, res.Reason == "DUPLICATE":
			return nil
		case res.Retryable:
			last = fmt.Errorf("neutral: the core asked to retry later: %s", safeReason(res.Reason))
		default:
			reason := safeReason(res.Reason)
			g.mu.Lock()
			g.rejects[reason]++
			g.mu.Unlock()
			return &PermanentError{Reason: reason}
		}
	}
	return last
}

// streamError reports the gRPC status class only. The raw error can carry addresses.
func streamError(err error) error {
	if s, ok := status.FromError(err); ok {
		return fmt.Errorf("neutral: agent channel stream failed (%s)", s.Code())
	}
	return errors.New("neutral: agent channel stream failed")
}

// safeReason keeps a reject reason to a short upper-case code, since it is logged.
func safeReason(r string) string {
	if r == "" || len(r) > 32 {
		return "UNKNOWN"
	}
	for _, c := range r {
		if (c < 'A' || c > 'Z') && c != '_' {
			return "UNKNOWN"
		}
	}
	return r
}

// sleep waits a full-jitter backoff before the next attempt of one event.
func (g *GRPC) sleep(ctx context.Context, retry int) error {
	t := time.NewTimer(expJitter(g.base, g.cap, retry, g.jitter(), true))
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// expJitter returns min(cap, base*2^(n-1)) scaled by r in [0,1): full jitter (0..d) when full
// is true, else equal jitter (d/2..d).
func expJitter(base, cap time.Duration, n int, r float64, full bool) time.Duration {
	d := base
	for i := 1; i < n && d < cap; i++ {
		d *= 2
	}
	if d > cap {
		d = cap
	}
	if full {
		return time.Duration(r * float64(d))
	}
	return d/2 + time.Duration(r*float64(d/2))
}

func (g *GRPC) gateClosed() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.now().Before(g.notAfter)
}

// fail records a stream failure and closes the gate for an exponential 1s to 60s with jitter.
func (g *GRPC) fail() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.failures++
	g.notAfter = g.now().Add(expJitter(g.gateBase, g.gateCap, g.failures, g.jitter(), false))
}

func (g *GRPC) ok() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.failures = 0
	g.notAfter = time.Time{}
}
