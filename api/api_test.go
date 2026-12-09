package api

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/patos-ufscar/ai-splunk-scheduler-priority/models"
)

const tok = "quack-token-0123456789abcdef0123456789abcdef0123"

func sha(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }

type fakeProvider struct{ n int }

func (f *fakeProvider) GetRecentDecisions(n int) []models.Decision {
	f.n = n
	return []models.Decision{{CycleID: "c1"}}
}

func newAuth(t *testing.T) *Authenticator {
	t.Helper()
	a, err := NewAuthenticator([]TokenEntry{{ID: "dash", SHA256: sha(tok)}})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func get(h http.Handler, method, path, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestHealthIsOpenAndAnswers(t *testing.T) {
	for _, auth := range []*Authenticator{nil, newAuth(t)} {
		h := NewAPIServer(":0", &fakeProvider{}, WithAuth(auth)).Handler()
		rec := get(h, "GET", "/health", "")
		if rec.Code != 200 || rec.Body.String() != "ok" {
			t.Errorf("GET /health: %d %q", rec.Code, rec.Body.String())
		}
		if rec := get(h, "HEAD", "/health", ""); rec.Code != 200 || rec.Body.Len() != 0 {
			t.Errorf("HEAD /health: %d body=%q", rec.Code, rec.Body.String())
		}
		if rec := get(h, "POST", "/health", ""); rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("POST /health: %d", rec.Code)
		}
	}
}

func TestDecisionsAreClosedWithoutAuthentication(t *testing.T) {
	p := &fakeProvider{}
	h := NewAPIServer(":0", p).Handler() // no WithAuth
	if rec := get(h, "GET", "/decisions", tok); rec.Code != http.StatusServiceUnavailable {
		t.Errorf("with no authenticator configured, want 503, got %d", rec.Code)
	}
	if p.n != 0 {
		t.Error("the provider must not be called when the API is closed")
	}
}

func TestDecisionsNeedAValidToken(t *testing.T) {
	p := &fakeProvider{}
	h := NewAPIServer(":0", p, WithAuth(newAuth(t))).Handler()
	if rec := get(h, "GET", "/decisions", ""); rec.Code != 401 || rec.Header().Get("WWW-Authenticate") == "" {
		t.Errorf("no token: %d", rec.Code)
	}
	if rec := get(h, "GET", "/decisions", "wrong"); rec.Code != 401 {
		t.Errorf("bad token: %d", rec.Code)
	}
	if p.n != 0 {
		t.Error("the provider must not be called for an unauthenticated request")
	}
	rec := get(h, "GET", "/decisions", tok)
	if rec.Code != 200 {
		t.Fatalf("valid token: %d", rec.Code)
	}
	var ds []models.Decision
	if err := json.Unmarshal(rec.Body.Bytes(), &ds); err != nil || len(ds) != 1 || p.n != 10 {
		t.Errorf("unexpected response: %v %v n=%d", ds, err, p.n)
	}
	if rec := get(h, "POST", "/decisions", tok); rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST /decisions: %d", rec.Code)
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Error("responses must not be cached")
	}
}

func TestDisabledAuthenticatorAcceptsEverything(t *testing.T) {
	h := NewAPIServer(":0", &fakeProvider{}, WithAuth(DisabledAuthenticator())).Handler()
	if rec := get(h, "GET", "/decisions", ""); rec.Code != 200 {
		t.Errorf("disabled: %d", rec.Code)
	}
}

func TestAuthenticatorConfigErrors(t *testing.T) {
	good := sha(tok)
	bad := map[string][]TokenEntry{
		"empty":        {},
		"bad id":       {{ID: "bad id", SHA256: good}},
		"duplicate id": {{ID: "a", SHA256: good}, {ID: "a", SHA256: good}},
		"bad hash":     {{ID: "a", SHA256: "xyz"}},
		"upper hash":   {{ID: "a", SHA256: strings.ToUpper(good)}},
	}
	for name, e := range bad {
		if _, err := NewAuthenticator(e); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}

func TestFromEnv(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	noFile := func(string) ([]byte, error) { return nil, os.ErrNotExist }
	if _, err := AuthenticatorFromEnv(env(nil), noFile); err == nil || !strings.Contains(err.Error(), "not configured") {
		t.Errorf("unconfigured must report ErrNotConfigured: %v", err)
	}
	a, err := AuthenticatorFromEnv(env(map[string]string{EnvAuth: "DISABLED"}), noFile)
	if err != nil || !a.IsDisabled() {
		t.Errorf("explicit disable: %v %v", a, err)
	}
	j, _ := json.Marshal([]TokenEntry{{ID: "a", SHA256: sha(tok)}})
	if a, err := AuthenticatorFromEnv(env(map[string]string{EnvTokens: string(j)}), noFile); err != nil || a.Count() != 1 {
		t.Errorf("inline: %v %v", a, err)
	}
	if a, err := AuthenticatorFromEnv(env(map[string]string{EnvTokensFile: "/x"}), func(string) ([]byte, error) { return j, nil }); err != nil || a.Count() != 1 {
		t.Errorf("file: %v %v", a, err)
	}
	if _, err := AuthenticatorFromEnv(env(map[string]string{EnvTokensFile: "/x"}), noFile); err == nil {
		t.Error("an unreadable token file must be an error")
	}
	if _, err := AuthenticatorFromEnv(env(map[string]string{EnvTokens: "{bad"}), noFile); err == nil {
		t.Error("bad JSON must be an error")
	}
}

func TestFailuresAreLoggedWithoutTheToken(t *testing.T) {
	var out strings.Builder
	oldWriter := logWriterSwap(&out)
	defer logWriterSwap(oldWriter)
	h := NewAPIServer(":0", &fakeProvider{}, WithAuth(newAuth(t))).Handler()
	get(h, "GET", "/decisions", "super-secret-wrong-token")
	if !strings.Contains(out.String(), "reason=bad-token") {
		t.Errorf("failure not logged: %q", out.String())
	}
	if strings.Contains(out.String(), "super-secret-wrong-token") {
		t.Error("the token leaked into the log")
	}
}
