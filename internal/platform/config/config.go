package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

// Config holds runtime configuration loaded from environment variables.
type Config struct {
	Port                                 string
	APIBasePath                          string
	DatabaseURL                          string
	SupabaseURL                          string
	SupabasePublishableKey               string
	RegisterIPRateLimitPerMinute         int
	RegisterIdentifierRateLimitPerMinute int
}

// Load reads configuration from the environment and validates required values.
func Load() (Config, error) {
	cfg := Config{
		Port:                                 envOrDefault("PORT", "8080"),
		APIBasePath:                          envOrDefault("API_BASE_PATH", "/api"),
		DatabaseURL:                          strings.TrimSpace(os.Getenv("DATABASE_URL")),
		SupabaseURL:                          strings.TrimSpace(os.Getenv("SUPABASE__URL")),
		SupabasePublishableKey:               firstNonEmpty(os.Getenv("SUPABASE__PUBLISHABLE_KEY"), os.Getenv("SUPABASE__ANON_KEY")),
		RegisterIPRateLimitPerMinute:         envIntOrDefault("REGISTER_IP_RATE_LIMIT_PER_MINUTE", 20),
		RegisterIdentifierRateLimitPerMinute: envIntOrDefault("REGISTER_IDENTIFIER_RATE_LIMIT_PER_MINUTE", 5),
	}

	if cfg.SupabaseURL == "" {
		if projectID := strings.TrimSpace(os.Getenv("SUPABASE__PROJECT_ID")); projectID != "" {
			cfg.SupabaseURL = "https://" + projectID + ".supabase.co"
		}
	}

	if cfg.DatabaseURL == "" {
		return Config{}, fmt.Errorf("DATABASE_URL is required")
	}
	if cfg.SupabaseURL == "" {
		return Config{}, fmt.Errorf("SUPABASE__URL or SUPABASE__PROJECT_ID is required")
	}
	if cfg.SupabasePublishableKey == "" {
		return Config{}, fmt.Errorf("SUPABASE__PUBLISHABLE_KEY or SUPABASE__ANON_KEY is required")
	}
	if cfg.RegisterIPRateLimitPerMinute <= 0 {
		return Config{}, fmt.Errorf("REGISTER_IP_RATE_LIMIT_PER_MINUTE must be positive")
	}
	if cfg.RegisterIdentifierRateLimitPerMinute <= 0 {
		return Config{}, fmt.Errorf("REGISTER_IDENTIFIER_RATE_LIMIT_PER_MINUTE must be positive")
	}

	return cfg, nil
}

func envOrDefault(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func envIntOrDefault(key string, fallback int) int {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return fallback
	}
	return parsed
}
