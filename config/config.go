package config

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

// Config holds all configuration for the AI Priority Service.
type Config struct {
	// Operating mode: "live" (default), "mock" (synthetic data, no infra), "dry-run" (real metrics, no BPF write)
	Mode string `env:"QUACK_MODE"`

	// Splunk connection
	SplunkHECURL    string        `env:"SPLUNK_HEC_URL"`
	SplunkHECToken  string        `env:"SPLUNK_HEC_TOKEN"`
	SplunkSearchURL string        `env:"SPLUNK_SEARCH_URL"`
	SplunkIndex     string        `env:"SPLUNK_INDEX"`

	// Collection
	MetricsInterval time.Duration `env:"METRICS_INTERVAL"`
	TargetNamespace string        `env:"TARGET_NAMESPACE"`

	// Decision engine
	DecisionInterval    time.Duration `env:"DECISION_INTERVAL"`
	MetricsWindow       time.Duration `env:"METRICS_WINDOW"`
	ConfidenceThreshold float64       `env:"CONFIDENCE_THRESHOLD"`
	ScoringMode         string        `env:"SCORING_MODE"`

	// Splunk AITK/DSDL
	AITKModelEndpoint   string        `env:"AITK_MODEL_ENDPOINT"`
	AITKModelName       string        `env:"AITK_MODEL_NAME"`
	ModelReloadInterval time.Duration `env:"MODEL_RELOAD_INTERVAL"`

	// Splunk MCP Server
	MCPEnabled      bool   `env:"MCP_ENABLED"`
	MCPListenAddr   string `env:"MCP_LISTEN_ADDR"`
	MCPAuthRequired bool   `env:"MCP_AUTH_REQUIRED"`

	// Safety
	CooldownPeriod    time.Duration `env:"COOLDOWN_PERIOD"`
	MaxChangesPerHour int           `env:"MAX_CHANGES_PER_HOUR"`
	StaleDataTimeout  time.Duration `env:"STALE_DATA_TIMEOUT"`

	// Agent
	BPFMapPath     string `env:"BPF_MAP_PATH"`
	ManualOverride bool   `env:"MANUAL_OVERRIDE"`
}

// Load reads configuration from environment variables and applies defaults.
func Load() (*Config, error) {
	cfg := &Config{
		Mode:                getEnv("QUACK_MODE", "live"),
		SplunkHECURL:        getEnv("SPLUNK_HEC_URL", ""),
		SplunkHECToken:      getEnv("SPLUNK_HEC_TOKEN", ""),
		SplunkSearchURL:     getEnv("SPLUNK_SEARCH_URL", ""),
		SplunkIndex:         getEnv("SPLUNK_INDEX", "scx_mus_metrics"),
		MetricsInterval:     getDurationEnv("METRICS_INTERVAL", 10*time.Second),
		TargetNamespace:     getEnv("TARGET_NAMESPACE", "default"),
		DecisionInterval:    getDurationEnv("DECISION_INTERVAL", 30*time.Second),
		MetricsWindow:       getDurationEnv("METRICS_WINDOW", 10*time.Minute),
		ConfidenceThreshold: getFloat64Env("CONFIDENCE_THRESHOLD", 0.5),
		ScoringMode:         getEnv("SCORING_MODE", "local"),
		AITKModelEndpoint:   getEnv("AITK_MODEL_ENDPOINT", ""),
		AITKModelName:       getEnv("AITK_MODEL_NAME", "scx_mus_prioritizer"),
		ModelReloadInterval: getDurationEnv("MODEL_RELOAD_INTERVAL", 5*time.Minute),
		MCPEnabled:          getBoolEnv("MCP_ENABLED", true),
		MCPListenAddr:       getEnv("MCP_LISTEN_ADDR", ":8081"),
		MCPAuthRequired:     getBoolEnv("MCP_AUTH_REQUIRED", true),
		CooldownPeriod:      getDurationEnv("COOLDOWN_PERIOD", 60*time.Second),
		MaxChangesPerHour:   getIntEnv("MAX_CHANGES_PER_HOUR", 10),
		StaleDataTimeout:    getDurationEnv("STALE_DATA_TIMEOUT", 2*time.Minute),
		BPFMapPath:          getEnv("BPF_MAP_PATH", "/sys/fs/bpf/scx_mus/priority_map"),
		ManualOverride:      getBoolEnv("MANUAL_OVERRIDE", false),
	}

	if err := cfg.Validate(); err != nil {
		return nil, err
	}

	return cfg, nil
}

// Validate checks that all required configuration fields are set.
// In mock mode, Splunk URLs are not required.
func (c *Config) Validate() error {
	if c.Mode == "mock" {
		// Mock mode requires nothing external
		return nil
	}
	if c.SplunkHECURL == "" {
		return fmt.Errorf("SPLUNK_HEC_URL is required (set QUACK_MODE=mock to run without Splunk)")
	}
	if c.SplunkHECToken == "" {
		return fmt.Errorf("SPLUNK_HEC_TOKEN is required (set QUACK_MODE=mock to run without Splunk)")
	}
	if c.SplunkSearchURL == "" {
		return fmt.Errorf("SPLUNK_SEARCH_URL is required (set QUACK_MODE=mock to run without Splunk)")
	}
	return nil
}

// IsMockMode returns true if running in mock/offline mode.
func (c *Config) IsMockMode() bool {
	return c.Mode == "mock"
}

// IsDryRunMode returns true if running in dry-run mode (real metrics, no BPF writes).
func (c *Config) IsDryRunMode() bool {
	return c.Mode == "dry-run"
}

func getEnv(key, defaultVal string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return defaultVal
}

func getDurationEnv(key string, defaultVal time.Duration) time.Duration {
	val := os.Getenv(key)
	if val == "" {
		return defaultVal
	}
	d, err := time.ParseDuration(val)
	if err != nil {
		return defaultVal
	}
	return d
}

func getFloat64Env(key string, defaultVal float64) float64 {
	val := os.Getenv(key)
	if val == "" {
		return defaultVal
	}
	f, err := strconv.ParseFloat(val, 64)
	if err != nil {
		return defaultVal
	}
	return f
}

func getIntEnv(key string, defaultVal int) int {
	val := os.Getenv(key)
	if val == "" {
		return defaultVal
	}
	i, err := strconv.Atoi(val)
	if err != nil {
		return defaultVal
	}
	return i
}

func getBoolEnv(key string, defaultVal bool) bool {
	val := os.Getenv(key)
	if val == "" {
		return defaultVal
	}
	b, err := strconv.ParseBool(val)
	if err != nil {
		return defaultVal
	}
	return b
}
