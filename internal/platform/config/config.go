package config

import (
	"fmt"
	"net"
	"net/url"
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
	SupabaseJWKSURL                      string
	SupabaseJWTIssuer                    string
	APIIPRateLimitPerMinute              int
	RegisterIPRateLimitPerMinute         int
	RegisterIdentifierRateLimitPerMinute int
	RateLimitIgnoredPaths                []string
	TrustedProxies                       []string
}

// Load reads configuration from the environment and validates required values.
func Load() (Config, error) {
	cfg := Config{
		Port:                                 envOrDefault("PORT", "8080"),
		APIBasePath:                          envOrDefault("API_BASE_PATH", "/api"),
		DatabaseURL:                          strings.TrimSpace(os.Getenv("DATABASE_URL")),
		SupabaseURL:                          strings.TrimSpace(os.Getenv("SUPABASE__URL")),
		SupabasePublishableKey:               firstNonEmpty(os.Getenv("SUPABASE__PUBLISHABLE_KEY"), os.Getenv("SUPABASE__ANON_KEY")),
		APIIPRateLimitPerMinute:              envIntOrDefault("API_IP_RATE_LIMIT_PER_MINUTE", 120),
		RegisterIPRateLimitPerMinute:         envIntOrDefault("REGISTER_IP_RATE_LIMIT_PER_MINUTE", 20),
		RegisterIdentifierRateLimitPerMinute: envIntOrDefault("REGISTER_IDENTIFIER_RATE_LIMIT_PER_MINUTE", 5),
		RateLimitIgnoredPaths:                envListOrDefault("RATE_LIMIT_IGNORED_PATHS", []string{"/healthz"}),
		TrustedProxies:                       envListOrDefault("TRUSTED_PROXIES", []string{"127.0.0.1", "::1"}),
	}

	if cfg.SupabaseURL == "" {
		if projectID := strings.TrimSpace(os.Getenv("SUPABASE__PROJECT_ID")); projectID != "" {
			cfg.SupabaseURL = "https://" + projectID + ".supabase.co"
		}
	}

	supabaseBaseURL := strings.TrimRight(cfg.SupabaseURL, "/")
	cfg.SupabaseJWKSURL = strings.TrimSpace(os.Getenv("SUPABASE__JWKS_URL"))
	if cfg.SupabaseJWKSURL == "" && supabaseBaseURL != "" {
		cfg.SupabaseJWKSURL = supabaseBaseURL + "/auth/v1/.well-known/jwks.json"
	}
	cfg.SupabaseJWTIssuer = strings.TrimSpace(os.Getenv("SUPABASE__JWT_ISSUER"))
	if cfg.SupabaseJWTIssuer == "" && supabaseBaseURL != "" {
		cfg.SupabaseJWTIssuer = supabaseBaseURL + "/auth/v1"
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
	if err := validateHTTPURL("SUPABASE__JWKS_URL", cfg.SupabaseJWKSURL); err != nil {
		return Config{}, err
	}
	if err := validateHTTPURL("SUPABASE__JWT_ISSUER", cfg.SupabaseJWTIssuer); err != nil {
		return Config{}, err
	}
	if cfg.APIIPRateLimitPerMinute <= 0 {
		return Config{}, fmt.Errorf("API_IP_RATE_LIMIT_PER_MINUTE must be positive")
	}
	if cfg.RegisterIPRateLimitPerMinute <= 0 {
		return Config{}, fmt.Errorf("REGISTER_IP_RATE_LIMIT_PER_MINUTE must be positive")
	}
	if cfg.RegisterIdentifierRateLimitPerMinute <= 0 {
		return Config{}, fmt.Errorf("REGISTER_IDENTIFIER_RATE_LIMIT_PER_MINUTE must be positive")
	}
	for _, path := range cfg.RateLimitIgnoredPaths {
		if !strings.HasPrefix(path, "/") {
			return Config{}, fmt.Errorf("RATE_LIMIT_IGNORED_PATHS entry %q must start with /", path)
		}
	}
	for _, proxy := range cfg.TrustedProxies {
		if net.ParseIP(proxy) != nil {
			continue
		}
		if _, _, err := net.ParseCIDR(proxy); err != nil {
			return Config{}, fmt.Errorf("TRUSTED_PROXIES entry %q must be an IP or CIDR", proxy)
		}
	}

	return cfg, nil
}

func validateHTTPURL(name, raw string) error {
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" {
		return fmt.Errorf("%s must be an absolute http(s) URL", name)
	}
	return nil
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

func envListOrDefault(key string, fallback []string) []string {
	raw, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(raw) == "" {
		return append([]string(nil), fallback...)
	}

	seen := make(map[string]struct{})
	values := make([]string, 0)
	for _, part := range strings.Split(raw, ",") {
		value := strings.TrimSpace(part)
		if value == "" {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		values = append(values, value)
	}
	if len(values) == 0 {
		return append([]string(nil), fallback...)
	}
	return values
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
