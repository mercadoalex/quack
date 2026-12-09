package config

import "testing"

func TestIsLoopbackAddr(t *testing.T) {
	for _, ok := range []string{"127.0.0.1:8080", "localhost:8081", "[::1]:8080"} {
		if !IsLoopbackAddr(ok) {
			t.Errorf("%s should be loopback", ok)
		}
	}
	for _, bad := range []string{":8080", "0.0.0.0:8080", "10.0.0.5:8080", "example.com:80", "garbage", ""} {
		if IsLoopbackAddr(bad) {
			t.Errorf("%s must not be loopback", bad)
		}
	}
}

func loadWithRequired(t *testing.T) *Config {
	t.Helper()
	t.Setenv("SPLUNK_HEC_URL", "https://splunk.example:8088")
	t.Setenv("SPLUNK_HEC_TOKEN", "x")
	t.Setenv("SPLUNK_SEARCH_URL", "https://splunk.example:8089")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestSecureDefaults(t *testing.T) {
	t.Setenv("API_LISTEN_ADDR", "")
	t.Setenv("MCP_AUTH_REQUIRED", "")
	cfg := loadWithRequired(t)
	if cfg.APIListenAddr != ":8080" {
		t.Errorf("API listen default %q", cfg.APIListenAddr)
	}
	if !cfg.MCPAuthRequired {
		t.Error("MCP authentication must be required by default")
	}
}

func TestAPIListenAddrOverride(t *testing.T) {
	t.Setenv("API_LISTEN_ADDR", "127.0.0.1:9000")
	if got := loadWithRequired(t).APIListenAddr; got != "127.0.0.1:9000" {
		t.Errorf("override %q", got)
	}
}
