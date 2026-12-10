package neutral

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	events "github.com/mercadoalex/titanops/shared/titanops-events"

	"github.com/patos-ufscar/ai-splunk-scheduler-priority/models"
)

// freshEvent returns a valid event with the current time, as the emitters check it with the real clock.
func freshEvent(t *testing.T) events.Event {
	t.Helper()
	m := testMapper()
	m.Now = nil
	m.NewID = events.NewUUIDv7
	d := baseDecision()
	d.Timestamp = time.Now()
	e, err := m.FromDecision(KindPriorityDecided, d)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func writeToken(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// Assembled at runtime so secret scanners do not flag the fixture.
var testToken = "tok-" + "abcdefghijklmnop" + "-" + "ROTATE1"

func TestDefaultModeIsNop(t *testing.T) {
	em, closer, err := NewEmitterFromEnv(func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = closer.Close() }()
	if _, ok := em.(Nop); !ok {
		t.Fatalf("default emitter is %T", em)
	}
	em2, _, err := NewEmitterFromEnv(func(k string) string {
		if k == EnvMode {
			return "disabled"
		}
		return ""
	})
	if _, ok := em2.(Nop); err != nil || !ok {
		t.Fatalf("disabled: %T %v", em2, err)
	}
	// Even with a URL and a token file set, a missing mode means no sending.
	hits := atomic.Int32{}
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	defer srv.Close()
	tok := writeToken(t, testToken)
	em3, _, err := NewEmitterFromEnv(func(k string) string {
		return map[string]string{EnvURL: srv.URL, EnvTokenFile: tok}[k]
	})
	if err != nil {
		t.Fatal(err)
	}
	p := NewPublisher(testMapper(), em3)
	if p.queue != nil {
		t.Fatal("the Nop publisher must not create a queue or a worker")
	}
	p.PublishDecision(KindPriorityDecided, baseDecision())
	p.Close()
	if hits.Load() != 0 {
		t.Fatal("the default mode made a request")
	}
}

func TestUnknownModeFailsClosed(t *testing.T) {
	for _, mode := range []string{"HTTP", "on", "true", "http ", "dry-run"} {
		if _, _, err := NewEmitterFromEnv(func(k string) string {
			if k == EnvMode {
				return mode
			}
			return ""
		}); err == nil {
			t.Errorf("mode %q accepted", mode)
		}
	}
}

func TestHTTPModeRequiresURLAndTokenFile(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	if _, _, err := NewEmitterFromEnv(env(map[string]string{EnvMode: "http", EnvURL: "https://x.example/ingest"})); err == nil {
		t.Error("http mode without a token file accepted")
	}
	if _, _, err := NewEmitterFromEnv(env(map[string]string{EnvMode: "http", EnvTokenFile: "/x"})); err == nil {
		t.Error("http mode without a URL accepted")
	}
}

func TestDryRunWritesOneLine(t *testing.T) {
	var buf bytes.Buffer
	l := NewLog(&buf)
	if err := l.Emit(context.Background(), freshEvent(t)); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if strings.Count(out, "\n") != 1 || !strings.HasSuffix(out, "\n") || !strings.Contains(out, `"specversion":"1.0"`) {
		t.Fatalf("output %q", out)
	}
	if _, err := events.ParseCloudEvent([]byte(strings.TrimSpace(out))); err != nil {
		t.Fatal(err)
	}
}

func TestDryRunFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "events.jsonl")
	em, closer, err := NewEmitterFromEnv(func(k string) string {
		return map[string]string{EnvMode: "dryrun", EnvFile: p}[k]
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := em.Emit(context.Background(), freshEvent(t)); err != nil {
		t.Fatal(err)
	}
	_ = closer.Close()
	b, _ := os.ReadFile(p)
	if !strings.Contains(string(b), "quack.priority.decided") {
		t.Fatalf("file %q", b)
	}
	if st, _ := os.Stat(p); st.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", st.Mode())
	}
}

// Every emitter refuses an event that fails events.Check or has a trust level other than unauthenticated.
func TestEmittersRefuseInvalidAndInternal(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("a refused event reached the network")
	}))
	defer srv.Close()
	h, err := NewHTTP(srv.URL, writeToken(t, testToken))
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	emitters := map[string]Emitter{"http": h, "log": NewLog(&buf)}

	internal := freshEvent(t)
	internal.TrustLevel = events.TrustInternal
	secret := freshEvent(t)
	secret.Evidence[0].Summary = "password=hunter2hunter2"
	badKey := freshEvent(t)
	badKey.Evidence[0].Attributes["api_token"] = "x"
	noSubject := freshEvent(t)
	noSubject.Subject = events.Subject{}
	stale := freshEvent(t)
	stale.Time = time.Now().Add(-3 * time.Hour)

	for name, em := range emitters {
		for label, e := range map[string]events.Event{"internal": internal, "secret": secret, "bad key": badKey, "no subject": noSubject, "stale": stale} {
			if err := em.Emit(context.Background(), e); err == nil {
				t.Errorf("%s accepted the %s event", name, label)
			}
		}
	}
	if buf.Len() != 0 {
		t.Fatal("the log emitter wrote a refused event")
	}
}

func TestHTTPSendsBearerAndCloudEvent(t *testing.T) {
	var gotAuth, gotCT, gotMethod string
	var gotBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotCT, gotMethod = r.Header.Get("Authorization"), r.Header.Get("Content-Type"), r.Method
		gotBody, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusAccepted)
	}))
	defer srv.Close()
	tokPath := writeToken(t, "  "+testToken+"\n")
	h, err := NewHTTP(srv.URL, tokPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Emit(context.Background(), freshEvent(t)); err != nil {
		t.Fatal(err)
	}
	if gotAuth != "Bearer "+testToken || gotCT != "application/cloudevents+json" || gotMethod != "POST" {
		t.Fatalf("auth=%q ct=%q method=%q", gotAuth, gotCT, gotMethod)
	}
	if _, err := events.ParseCloudEvent(gotBody); err != nil {
		t.Fatal(err)
	}
	// Rotation: the next send reads the new token.
	if err := os.WriteFile(tokPath, []byte("new-token-value-0123456789"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := h.Emit(context.Background(), freshEvent(t)); err != nil || gotAuth != "Bearer new-token-value-0123456789" {
		t.Fatalf("rotation: %v %q", err, gotAuth)
	}
}

func TestHTTPNoTokenNoRequest(t *testing.T) {
	hits := atomic.Int32{}
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	defer srv.Close()
	dir := t.TempDir()
	cases := map[string]string{
		"missing":        filepath.Join(dir, "absent"),
		"empty":          writeToken(t, ""),
		"whitespace":     writeToken(t, " \n\t "),
		"control char":   writeToken(t, "abc\x00def"),
		"inner newline":  writeToken(t, "abc\ndef"),
		"inner space":    writeToken(t, "abc def"),
		"non ascii":      writeToken(t, "abc\u00e9def"),
		"oversize":       writeToken(t, strings.Repeat("a", MaxTokenFileBytes+1)),
		"is a directory": dir,
	}
	for name, path := range cases {
		h, err := NewHTTP(srv.URL, path)
		if err != nil {
			t.Fatal(err)
		}
		if err := h.Emit(context.Background(), freshEvent(t)); err == nil {
			t.Errorf("%s: emit succeeded", name)
		}
	}
	if _, err := NewHTTP(srv.URL, ""); err == nil {
		t.Error("an empty token file path was accepted")
	}
	if hits.Load() != 0 {
		t.Fatalf("%d requests were sent without a valid token", hits.Load())
	}
	// A token of exactly the maximum size is read.
	ok := writeToken(t, strings.Repeat("a", MaxTokenFileBytes))
	if _, err := readToken(ok); err != nil {
		t.Fatalf("max size token: %v", err)
	}
}

func TestURLPolicy(t *testing.T) {
	good := []string{"https://events.example.com/ingest", "http://127.0.0.1:8080/x", "http://localhost/x", "http://[::1]:9/x"}
	bad := []string{"http://events.example.com/ingest", "http://10.0.0.1/x", "ftp://localhost/x", "https://user:pw@host/x", "https://", "events.example.com", "", "http://127.0.0.1.evil.com/", "file:///etc/passwd"}
	for _, u := range good {
		if _, err := NewHTTP(u, "/t"); err != nil {
			t.Errorf("%q rejected: %v", u, err)
		}
	}
	for _, u := range bad {
		if _, err := NewHTTP(u, "/t"); err == nil {
			t.Errorf("%q accepted", u)
		}
	}
}

func TestHTTPRedirectNotFollowed(t *testing.T) {
	target := atomic.Int32{}
	tsrv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { target.Add(1) }))
	defer tsrv.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, tsrv.URL, http.StatusTemporaryRedirect)
	}))
	defer srv.Close()
	h, _ := NewHTTP(srv.URL, writeToken(t, testToken))
	err := h.Emit(context.Background(), freshEvent(t))
	if err == nil {
		t.Fatal("a redirect answer must be an error")
	}
	if target.Load() != 0 {
		t.Fatal("the redirect was followed, the bearer token would have been forwarded")
	}
}

func TestHTTPNon2xxAndTokenNotInError(t *testing.T) {
	for _, code := range []int{400, 401, 500, 301} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// The receiver echoes the credential in its body; it must not surface.
			w.WriteHeader(code)
			_, _ = io.WriteString(w, r.Header.Get("Authorization"))
		}))
		h, _ := NewHTTP(srv.URL, writeToken(t, testToken))
		err := h.Emit(context.Background(), freshEvent(t))
		srv.Close()
		if err == nil {
			t.Errorf("status %d accepted", code)
			continue
		}
		if strings.Contains(err.Error(), testToken) {
			t.Errorf("the token is in the error: %v", err)
		}
	}
	// Connection failure: neither the token nor the URL appears in the error.
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	url := srv.URL
	srv.Close()
	h, _ := NewHTTP(url+"/secret-path", writeToken(t, testToken))
	err := h.Emit(context.Background(), freshEvent(t))
	if err == nil || strings.Contains(err.Error(), testToken) || strings.Contains(err.Error(), "secret-path") {
		t.Fatalf("connection error: %v", err)
	}
}

func TestHTTPResponseBodyLimitedAndTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(bytes.Repeat([]byte("x"), 10<<20))
	}))
	defer srv.Close()
	h, _ := NewHTTP(srv.URL, writeToken(t, testToken))
	if err := h.Emit(context.Background(), freshEvent(t)); err != nil {
		t.Fatalf("a large 200 body must be discarded without error: %v", err)
	}

	block := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-block }))
	defer slow.Close()
	defer close(block)
	h2, _ := NewHTTP(slow.URL, writeToken(t, testToken))
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	if err := h2.Emit(ctx, freshEvent(t)); err == nil {
		t.Fatal("a stalled receiver must produce an error")
	}
	if time.Since(start) > 3*time.Second {
		t.Fatal("the request was not bounded by the context")
	}
}

func TestHTTPBodyIsBounded(t *testing.T) {
	var size int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		size = len(b)
	}))
	defer srv.Close()
	h, _ := NewHTTP(srv.URL, writeToken(t, testToken))
	e := freshEvent(t)
	for i := 0; i < events.MaxEvidence; i++ {
		e.Evidence = append(e.Evidence, events.Evidence{Kind: "x", Summary: strings.Repeat("a", events.MaxSummaryLen)})
	}
	e.Evidence = e.Evidence[:events.MaxEvidence]
	if err := h.Emit(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	if size == 0 || size > events.MaxCloudEventBytes {
		t.Fatalf("body of %d bytes", size)
	}
}

// slowEmitter blocks until released, to fill the publisher queue.
type slowEmitter struct {
	release chan struct{}
	mu      sync.Mutex
	n       int
}

func (s *slowEmitter) Emit(ctx context.Context, e events.Event) error {
	<-s.release
	s.mu.Lock()
	s.n++
	s.mu.Unlock()
	return nil
}

func TestPublisherNeverBlocksAndDropsOnOverflow(t *testing.T) {
	em := &slowEmitter{release: make(chan struct{})}
	p := NewPublisher(testMapper(), em)
	m := testMapper()
	m.Now = nil
	p.mapper = m
	d := baseDecision()
	d.Timestamp = time.Now()
	done := make(chan struct{})
	go func() {
		for i := 0; i < QueueSize*3; i++ {
			p.PublishDecision(KindPriorityDecided, d)
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("PublishDecision blocked")
	}
	_, dropped, _ := p.Stats()
	if dropped < uint64(QueueSize) {
		t.Fatalf("dropped %d", dropped)
	}
	close(em.release)
	p.Close()
	p.PublishDecision(KindPriorityDecided, d) // after Close: no panic
}

func TestPublisherCountsInvalidAndFailures(t *testing.T) {
	var buf bytes.Buffer
	p := NewPublisher(&Mapper{Namespace: "prod", NewID: events.NewUUIDv7}, NewLog(&buf))
	d := baseDecision()
	d.Timestamp = time.Now()
	d.Reasoning = "token=ghp_abcdefghijklmnopqrstuvwxyz0123456789"
	p.PublishDecision(KindQueryFailed, d)
	d.Reasoning = "ok"
	p.PublishDecision(KindPriorityDecided, d)
	p.Close()
	sent, dropped, failed := p.Stats()
	if sent != 1 || dropped != 1 || failed != 0 {
		t.Fatalf("sent=%d dropped=%d failed=%d", sent, dropped, failed)
	}
	if strings.Contains(buf.String(), "ghp_") {
		t.Fatal("secret reached the emitter")
	}
}

var _ = models.Decision{}

// ctxEmitter blocks until its context is cancelled, like a receiver that never answers.
type ctxEmitter struct{ calls atomic.Int32 }

func (c *ctxEmitter) Emit(ctx context.Context, e events.Event) error {
	c.calls.Add(1)
	<-ctx.Done()
	return ctx.Err()
}

func TestCloseIsBoundedByDrainDeadline(t *testing.T) {
	em := &ctxEmitter{}
	p := NewPublisher(testMapper(), em)
	p.drain = 100 * time.Millisecond
	m := testMapper()
	m.Now = nil
	p.mapper = m
	d := baseDecision()
	d.Timestamp = time.Now()
	for i := 0; i < 10; i++ {
		p.PublishDecision(KindPriorityDecided, d)
	}
	start := time.Now()
	p.Close()
	if el := time.Since(start); el > 2*time.Second {
		t.Fatalf("Close took %s", el)
	}
	if n := em.calls.Load(); n > 2 {
		t.Fatalf("backlog was not dropped, %d sends", n)
	}
	_, dropped, failed := p.Stats()
	if dropped+failed < 9 {
		t.Fatalf("dropped %d failed %d", dropped, failed)
	}
}
