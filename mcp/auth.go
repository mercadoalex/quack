package mcp

import (
	"fmt"
	"net/http"
	"strings"
)

// authMiddleware validates Splunk session tokens against the Splunk REST API.
// If required is false, authentication is skipped and the request proceeds.
func authMiddleware(next http.Handler, splunkURL string, httpClient *http.Client, required bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !required {
			next.ServeHTTP(w, r)
			return
		}

		token := extractSplunkToken(r)
		if token == "" {
			http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
			return
		}

		if !validateSplunkToken(token, splunkURL, httpClient) {
			http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
			return
		}

		next.ServeHTTP(w, r)
	})
}

// extractSplunkToken extracts the token from the Authorization header.
// Expected format: "Splunk <token>"
func extractSplunkToken(r *http.Request) string {
	authHeader := r.Header.Get("Authorization")
	if authHeader == "" {
		return ""
	}

	parts := strings.SplitN(authHeader, " ", 2)
	if len(parts) != 2 {
		return ""
	}

	if !strings.EqualFold(parts[0], "Splunk") {
		return ""
	}

	return strings.TrimSpace(parts[1])
}

// validateSplunkToken validates the token by calling the Splunk REST API.
// It calls GET <splunkURL>/services/authentication/current-context with the token.
// Returns true if Splunk responds with 200, false otherwise.
func validateSplunkToken(token string, splunkURL string, httpClient *http.Client) bool {
	url := fmt.Sprintf("%s/services/authentication/current-context", strings.TrimRight(splunkURL, "/"))

	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return false
	}

	req.Header.Set("Authorization", fmt.Sprintf("Splunk %s", token))

	resp, err := httpClient.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()

	return resp.StatusCode == http.StatusOK
}
