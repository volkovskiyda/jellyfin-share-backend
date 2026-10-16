package config

import (
	"os"
	"strconv"
	"time"
)

type Config struct {
	Port                    int
	DatabaseDSN             string
	JellyfinBaseURL         string
	JellyfinAPIKey          string
	BackendAPIKey           string
	PublicBaseURL           string
	SessionHeartbeatTimeout time.Duration
	LogLevel                string
	RateLimitRequests       int
	RateLimitWindow         time.Duration

	// Jellyfin session reporting (see internal/jellyfin/reporter.go)
	ReportSessions   bool
	JellyfinUsername string
	JellyfinPassword string
	ForwardViewerIP  bool
	SessionIdleStop  time.Duration
}

func Load() *Config {
	return &Config{
		Port:                    getEnvInt("JFSHARE_PORT", 8097),
		DatabaseDSN:             getEnv("JFSHARE_DB_DSN", "postgres://jfshare:jfshare@localhost:5432/jfshare?sslmode=disable"),
		JellyfinBaseURL:         getEnv("JFSHARE_JELLYFIN_BASE_URL", "http://localhost:8096"),
		JellyfinAPIKey:          getEnv("JFSHARE_JELLYFIN_API_KEY", ""),
		BackendAPIKey:           getEnv("JFSHARE_BACKEND_API_KEY", ""),
		PublicBaseURL:           getEnv("JFSHARE_PUBLIC_BASE_URL", "http://localhost:8097"),
		SessionHeartbeatTimeout: time.Duration(getEnvInt("JFSHARE_SESSION_HEARTBEAT_TIMEOUT_SECONDS", 120)) * time.Second,
		LogLevel:                getEnv("JFSHARE_LOG_LEVEL", "info"),
		RateLimitRequests:       getEnvInt("JFSHARE_RATE_LIMIT_REQUESTS", 100),
		RateLimitWindow:         time.Duration(getEnvInt("JFSHARE_RATE_LIMIT_WINDOW_SECONDS", 60)) * time.Second,

		ReportSessions:   getEnvBool("JFSHARE_REPORT_SESSIONS", true),
		JellyfinUsername: getEnv("JFSHARE_JELLYFIN_USERNAME", ""),
		JellyfinPassword: getEnv("JFSHARE_JELLYFIN_PASSWORD", ""),
		ForwardViewerIP:  getEnvBool("JFSHARE_FORWARD_VIEWER_IP", true),
		SessionIdleStop:  time.Duration(getEnvInt("JFSHARE_SESSION_IDLE_STOP_SECONDS", 60)) * time.Second,
	}
}

func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}

func getEnvBool(key string, defaultValue bool) bool {
	if value := os.Getenv(key); value != "" {
		if b, err := strconv.ParseBool(value); err == nil {
			return b
		}
	}
	return defaultValue
}

func getEnvInt(key string, defaultValue int) int {
	if value := os.Getenv(key); value != "" {
		if intValue, err := strconv.Atoi(value); err == nil {
			return intValue
		}
	}
	return defaultValue
}
