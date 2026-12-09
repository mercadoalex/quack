package mcp

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func okHandler(called *atomic.Int32) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called.Add(1)
		w.WriteHeader(http.StatusOK)
	})
}

func TestExtractSplunkToken(t *testing.T) {
	cases := map[string]string{
		"Splunk abc":   "abc",
		"splunk abc":   "abc",
		"Splunk  abc ": "abc",
		"Bearer abc":   "",
		"Splunk":       "",
		"":             "",
	}
	for h, want := range cases {
		r := httptest.NewRequest("GET", "/", nil)
		if h != "" {
			r.Header.Set("Authorization", h)
		}
		if got := extractSplunkToken(r); got != want {
			t.Errorf("header %q: got %q, want %q", h, got, want)
		}
	}
}

func TestAuthMiddlewareValidatesAgainstSplunk(t *testing.T) {
	var asked atomic.Int32
	splunk := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		if r.URL.Path != "/services/authentication/current-context" {
			w.WriteHeader(404)
			return
		}
		if r.Header.Get("Authorization") == "Splunk good" {
			w.WriteHeader(200)
			return
		}
		w.WriteHeader(401)
	}))
	defer splunk.Close()

	var called atomic.Int32
	h := authMiddleware(okHandler(&called), splunk.URL+"/", splunk.Client(), true)
	do := func(header string) int {
		r := httptest.NewRequest("GET", "/mcp/resources", nil)
		if header != "" {
			r.Header.Set("Authorization", header)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec.Code
	}
	if got := do(""); got != 401 {
		t.Errorf("no token: %d", got)
	}
	if asked.Load() != 0 {
		t.Error("a request with no token must not call Splunk")
	}
	if got := do("Splunk bad"); got != 401 {
		t.Errorf("bad token: %d", got)
	}
	if called.Load() != 0 {
		t.Error("the handler ran for a bad token")
	}
	if got := do("Splunk good"); got != 200 || called.Load() != 1 {
		t.Errorf("good token: %d called=%d", got, called.Load())
	}
}

func TestAuthMiddlewareFailsClosedWhenSplunkIsUnreachable(t *testing.T) {
	var called atomic.Int32
	h := authMiddleware(okHandler(&called), "http://127.0.0.1:1", &http.Client{}, true)
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Authorization", "Splunk anything")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	if rec.Code != 401 || called.Load() != 0 {
		t.Errorf("unreachable Splunk must deny: %d called=%d", rec.Code, called.Load())
	}
}

func TestAuthMiddlewareNotRequiredLetsEverythingThrough(t *testing.T) {
	var called atomic.Int32
	h := authMiddleware(okHandler(&called), "", &http.Client{}, false)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != 200 || called.Load() != 1 {
		t.Errorf("not required: %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "unauthorized") {
		t.Error("unexpected body")
	}
}
