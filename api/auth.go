package api

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"strings"
)

// Environment variables read by AuthenticatorFromEnv.
const (
	// EnvTokensFile is the path of a JSON file with the credentials. Prefer it: mount it from a Secret.
	EnvTokensFile = "API_TOKENS_FILE"
	// EnvTokens holds the credentials as JSON. Use only when a file is impractical.
	EnvTokens = "API_TOKENS"
	// EnvAuth set to "disabled" turns authentication off. It is accepted only when the API listens on
	// a loopback address.
	EnvAuth = "API_AUTH"
)

// ErrNotConfigured is returned by AuthenticatorFromEnv when no credentials are configured and
// authentication was not explicitly disabled.
var ErrNotConfigured = errors.New("API authentication is not configured")

// TokenEntry is one read-only credential. Only the SHA-256 of the token is stored. Create one with:
//
//	TOKEN=$(python3 -c 'import secrets; print(secrets.token_hex(32))')
//	printf %s "$TOKEN" | sha256sum
type TokenEntry struct {
	ID     string `json:"id"`
	SHA256 string `json:"sha256"`
}

var (
	idRe     = regexp.MustCompile(`^[A-Za-z0-9._@-]{1,64}$`)
	sha256Re = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

type credential struct {
	id   string
	hash [sha256.Size]byte
}

// Authenticator checks bearer tokens for the read-only API.
type Authenticator struct {
	creds    []credential
	disabled bool
}

// NewAuthenticator builds an Authenticator. It rejects invalid entries, duplicate ids and an empty list.
func NewAuthenticator(entries []TokenEntry) (*Authenticator, error) {
	if len(entries) == 0 {
		return nil, errors.New("no tokens configured")
	}
	a := &Authenticator{}
	seen := map[string]bool{}
	for i, e := range entries {
		if !idRe.MatchString(e.ID) {
			return nil, fmt.Errorf("token entry %d: id must match %s", i, idRe)
		}
		if seen[e.ID] {
			return nil, fmt.Errorf("token entry %d: duplicate id %q", i, e.ID)
		}
		seen[e.ID] = true
		if !sha256Re.MatchString(e.SHA256) {
			return nil, fmt.Errorf("token entry %q: sha256 must be 64 lowercase hex characters", e.ID)
		}
		raw, _ := hex.DecodeString(e.SHA256)
		var h [sha256.Size]byte
		copy(h[:], raw)
		a.creds = append(a.creds, credential{id: e.ID, hash: h})
	}
	return a, nil
}

// DisabledAuthenticator accepts every request. Use it only on a loopback address.
func DisabledAuthenticator() *Authenticator { return &Authenticator{disabled: true} }

// IsDisabled reports whether authentication is turned off.
func (a *Authenticator) IsDisabled() bool { return a != nil && a.disabled }

// Count returns the number of credentials.
func (a *Authenticator) Count() int {
	if a == nil {
		return 0
	}
	return len(a.creds)
}

// AuthenticatorFromEnv reads the credentials. It returns ErrNotConfigured (wrapped) when nothing is
// configured, so the caller can keep the service running while the API stays closed.
func AuthenticatorFromEnv(getenv func(string) string, readFile func(string) ([]byte, error)) (*Authenticator, error) {
	if strings.EqualFold(strings.TrimSpace(getenv(EnvAuth)), "disabled") {
		return DisabledAuthenticator(), nil
	}
	var raw []byte
	switch {
	case getenv(EnvTokensFile) != "":
		b, err := readFile(getenv(EnvTokensFile))
		if err != nil {
			return nil, fmt.Errorf("reading %s: %w", EnvTokensFile, err)
		}
		raw = b
	case getenv(EnvTokens) != "":
		raw = []byte(getenv(EnvTokens))
	default:
		return nil, fmt.Errorf("%w: set %s (preferred) or %s, or %s=disabled on a loopback address", ErrNotConfigured, EnvTokensFile, EnvTokens, EnvAuth)
	}
	var entries []TokenEntry
	if err := json.Unmarshal(raw, &entries); err != nil {
		return nil, fmt.Errorf("parsing tokens: %w", err)
	}
	return NewAuthenticator(entries)
}

func bearerToken(r *http.Request) string {
	h := r.Header.Get("Authorization")
	const prefix = "Bearer "
	if len(h) > len(prefix) && strings.EqualFold(h[:len(prefix)], prefix) {
		return strings.TrimSpace(h[len(prefix):])
	}
	return ""
}

// lookup compares against every credential so timing does not reveal which one matched.
func (a *Authenticator) lookup(token string) (string, bool) {
	sum := sha256.Sum256([]byte(token))
	id, found := "", false
	for i := range a.creds {
		if subtle.ConstantTimeCompare(sum[:], a.creds[i].hash[:]) == 1 {
			id, found = a.creds[i].id, true
		}
	}
	return id, found
}

// Require wraps next so it runs only for a valid token. With no Authenticator the API is closed: 503.
// Failures are logged without the token.
func (a *Authenticator) Require(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		setSecurityHeaders(w)
		if a == nil {
			http.Error(w, "API authentication is not configured", http.StatusServiceUnavailable)
			return
		}
		if a.disabled {
			next.ServeHTTP(w, r)
			return
		}
		token := bearerToken(r)
		if token == "" {
			log.Printf("[WARN] api auth failure: remote=%s path=%s reason=no-token", r.RemoteAddr, r.URL.Path)
			w.Header().Set("WWW-Authenticate", `Bearer realm="quack"`)
			http.Error(w, "authentication required", http.StatusUnauthorized)
			return
		}
		if _, ok := a.lookup(token); !ok {
			log.Printf("[WARN] api auth failure: remote=%s path=%s reason=bad-token", r.RemoteAddr, r.URL.Path)
			w.Header().Set("WWW-Authenticate", `Bearer realm="quack"`)
			http.Error(w, "authentication required", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func setSecurityHeaders(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
}
