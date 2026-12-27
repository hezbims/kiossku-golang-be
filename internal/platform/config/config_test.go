package config

import (
	"strings"
	"testing"
)

func setBaseEnv(t *testing.T) {
	t.Helper()
	t.Setenv("DATABASE_URL", "postgres://postgres:postgres@127.0.0.1:54322/postgres")
	t.Setenv("SUPABASE__URL", "https://example.supabase.co/")
	t.Setenv("SUPABASE__PUBLISHABLE_KEY", "sb_publishable_test")
	t.Setenv("SUPABASE__JWKS_URL", "")
	t.Setenv("SUPABASE__JWT_ISSUER", "")
}

func TestLoadDerivesSupabaseJWTConfig(t *testing.T) {
	setBaseEnv(t)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if got, want := cfg.SupabaseJWKSURL, "https://example.supabase.co/auth/v1/.well-known/jwks.json"; got != want {
		t.Errorf("SupabaseJWKSURL = %q, want %q", got, want)
	}
	if got, want := cfg.SupabaseJWTIssuer, "https://example.supabase.co/auth/v1"; got != want {
		t.Errorf("SupabaseJWTIssuer = %q, want %q", got, want)
	}
}

func TestLoadUsesSupabaseJWTConfigOverrides(t *testing.T) {
	setBaseEnv(t)
	t.Setenv("SUPABASE__JWKS_URL", "https://auth.example.com/jwks.json")
	t.Setenv("SUPABASE__JWT_ISSUER", "https://auth.example.com")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.SupabaseJWKSURL != "https://auth.example.com/jwks.json" {
		t.Errorf("SupabaseJWKSURL = %q", cfg.SupabaseJWKSURL)
	}
	if cfg.SupabaseJWTIssuer != "https://auth.example.com" {
		t.Errorf("SupabaseJWTIssuer = %q", cfg.SupabaseJWTIssuer)
	}
}

func TestLoadRejectsInvalidSupabaseJWTConfig(t *testing.T) {
	tests := []struct {
		name    string
		env     string
		value   string
		wantErr string
	}{
		{
			name:    "invalid jwks url",
			env:     "SUPABASE__JWKS_URL",
			value:   "not-a-url",
			wantErr: "SUPABASE__JWKS_URL",
		},
		{
			name:    "invalid issuer",
			env:     "SUPABASE__JWT_ISSUER",
			value:   "ftp://example.com",
			wantErr: "SUPABASE__JWT_ISSUER",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setBaseEnv(t)
			t.Setenv(tt.env, tt.value)

			_, err := Load()
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("Load() error = %v, want error containing %q", err, tt.wantErr)
			}
		})
	}
}
