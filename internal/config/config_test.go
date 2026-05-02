package config

import (
	"testing"
	"time"
)

func TestLoadDefaults(t *testing.T) {
	envs := []string{
		"JFSHARE_PORT",
		"JFSHARE_DB_DSN",
		"JFSHARE_JELLYFIN_BASE_URL",
		"JFSHARE_JELLYFIN_API_KEY",
		"JFSHARE_BACKEND_API_KEY",
		"JFSHARE_PUBLIC_BASE_URL",
		"JFSHARE_SESSION_HEARTBEAT_TIMEOUT_SECONDS",
		"JFSHARE_LOG_LEVEL",
		"JFSHARE_RATE_LIMIT_REQUESTS",
		"JFSHARE_RATE_LIMIT_WINDOW_SECONDS",
	}
	for _, e := range envs {
		t.Setenv(e, "")
	}

	cfg := Load()

	if cfg.Port != 8097 {
		t.Errorf("Port = %d, want 8097", cfg.Port)
	}
	if cfg.JellyfinBaseURL != "http://localhost:8096" {
		t.Errorf("JellyfinBaseURL = %q, want default", cfg.JellyfinBaseURL)
	}
	if cfg.PublicBaseURL != "http://localhost:8097" {
		t.Errorf("PublicBaseURL = %q, want default", cfg.PublicBaseURL)
	}
	if cfg.SessionHeartbeatTimeout != 120*time.Second {
		t.Errorf("SessionHeartbeatTimeout = %v, want 120s", cfg.SessionHeartbeatTimeout)
	}
	if cfg.LogLevel != "info" {
		t.Errorf("LogLevel = %q, want info", cfg.LogLevel)
	}
	if cfg.RateLimitRequests != 100 {
		t.Errorf("RateLimitRequests = %d, want 100", cfg.RateLimitRequests)
	}
	if cfg.RateLimitWindow != 60*time.Second {
		t.Errorf("RateLimitWindow = %v, want 60s", cfg.RateLimitWindow)
	}
}

func TestLoadEnvOverrides(t *testing.T) {
	t.Setenv("JFSHARE_PORT", "9000")
	t.Setenv("JFSHARE_JELLYFIN_API_KEY", "jf-key")
	t.Setenv("JFSHARE_BACKEND_API_KEY", "be-key")
	t.Setenv("JFSHARE_LOG_LEVEL", "debug")
	t.Setenv("JFSHARE_SESSION_HEARTBEAT_TIMEOUT_SECONDS", "300")

	cfg := Load()

	if cfg.Port != 9000 {
		t.Errorf("Port = %d, want 9000", cfg.Port)
	}
	if cfg.JellyfinAPIKey != "jf-key" {
		t.Errorf("JellyfinAPIKey = %q, want jf-key", cfg.JellyfinAPIKey)
	}
	if cfg.BackendAPIKey != "be-key" {
		t.Errorf("BackendAPIKey = %q, want be-key", cfg.BackendAPIKey)
	}
	if cfg.LogLevel != "debug" {
		t.Errorf("LogLevel = %q, want debug", cfg.LogLevel)
	}
	if cfg.SessionHeartbeatTimeout != 300*time.Second {
		t.Errorf("SessionHeartbeatTimeout = %v, want 300s", cfg.SessionHeartbeatTimeout)
	}
}

func TestLoadInvalidIntFallsBack(t *testing.T) {
	t.Setenv("JFSHARE_PORT", "not-a-number")
	t.Setenv("JFSHARE_RATE_LIMIT_REQUESTS", "abc")

	cfg := Load()

	if cfg.Port != 8097 {
		t.Errorf("Port = %d, want fallback 8097", cfg.Port)
	}
	if cfg.RateLimitRequests != 100 {
		t.Errorf("RateLimitRequests = %d, want fallback 100", cfg.RateLimitRequests)
	}
}
