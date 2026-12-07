package config_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/boobachad/elearning/internal/config"
)

func setRequiredEnv(t *testing.T) {
	t.Helper()
	t.Setenv("DATABASE_URL", "postgres://elearn:pass@localhost:5432/elearn?sslmode=disable")
	t.Setenv("GOOGLE_CLIENT_ID", "client-id.apps.googleusercontent.com")
	t.Setenv("S3_ENDPOINT", "localhost:9000")
	t.Setenv("S3_BUCKET", "elearn")
	t.Setenv("S3_ACCESS_KEY", "minioadmin")
	t.Setenv("S3_SECRET_KEY", "minioadmin_dev_password")
}

func TestLoadSuccessWithDefaults(t *testing.T) {
	t.Chdir(t.TempDir())
	setRequiredEnv(t)

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("expected valid config, got error: %v", err)
	}
	if cfg.Port != 8080 {
		t.Fatalf("expected default port 8080, got %d", cfg.Port)
	}
	if cfg.S3Region != "us-east-1" {
		t.Fatalf("expected default S3Region us-east-1, got %q", cfg.S3Region)
	}
	if cfg.S3UseSSL {
		t.Fatalf("expected S3UseSSL false by default")
	}
	if cfg.SessionCookieSecure {
		t.Fatalf("expected SessionCookieSecure false by default")
	}
	if cfg.SessionIdleTTL != 14*24*time.Hour {
		t.Fatalf("expected SessionIdleTTL 336h, got %v", cfg.SessionIdleTTL)
	}
	if cfg.SessionMaxTTL != 30*24*time.Hour {
		t.Fatalf("expected SessionMaxTTL 720h, got %v", cfg.SessionMaxTTL)
	}
	if cfg.InstitutionTimezone != "UTC" {
		t.Fatalf("expected default InstitutionTimezone UTC, got %q", cfg.InstitutionTimezone)
	}
	if cfg.InstitutionLocation == nil || cfg.InstitutionLocation.String() != "UTC" {
		t.Fatalf("expected default InstitutionLocation UTC, got %v", cfg.InstitutionLocation)
	}
}

func TestLoadFailsOnMissingRequiredEnv(t *testing.T) {
	required := []string{
		"DATABASE_URL",
		"GOOGLE_CLIENT_ID",
		"S3_ENDPOINT",
		"S3_BUCKET",
		"S3_ACCESS_KEY",
		"S3_SECRET_KEY",
	}

	for _, missing := range required {
		t.Run("missing_"+missing, func(t *testing.T) {
			t.Chdir(t.TempDir())
			setRequiredEnv(t)
			t.Setenv(missing, "   ")

			_, err := config.Load()
			if err == nil {
				t.Fatalf("expected error when %s is empty, got nil", missing)
			}
		})
	}
}

func TestLoadParsesDotEnvAndFailsOnMalformedDotEnv(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	// Clear env vars so values come from .env.
	for _, k := range []string{"DATABASE_URL", "GOOGLE_CLIENT_ID", "S3_ENDPOINT", "S3_BUCKET", "S3_ACCESS_KEY", "S3_SECRET_KEY"} {
		t.Setenv(k, "")
	}

	validEnv := `DATABASE_URL="postgres://u:p@localhost:5432/db?sslmode=disable"
GOOGLE_CLIENT_ID="gid-123"
S3_ENDPOINT="localhost:9000"
S3_BUCKET="elearn"
S3_ACCESS_KEY="ak"
S3_SECRET_KEY="sk#withhash"
PORT=9090
SESSION_COOKIE_SECURE=true
`
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(validEnv), 0o600); err != nil {
		t.Fatalf("write .env: %v", err)
	}

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("expected valid .env load, got error: %v", err)
	}
	if cfg.S3SecretKey != "sk#withhash" {
		t.Fatalf("expected quoted # preserved by godotenv, got %q", cfg.S3SecretKey)
	}
	if cfg.Port != 9090 || !cfg.SessionCookieSecure {
		t.Fatalf("unexpected parsed optionals: port=%d secure=%v", cfg.Port, cfg.SessionCookieSecure)
	}

	malformed := "DATABASE_URL=\"unterminated\n"
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(malformed), 0o600); err != nil {
		t.Fatalf("write malformed .env: %v", err)
	}
	if _, err := config.Load(); err == nil {
		t.Fatalf("expected malformed .env to fail fast, got nil")
	}
}

func TestLoadRejectsInvalidTypedValues(t *testing.T) {
	t.Chdir(t.TempDir())
	setRequiredEnv(t)
	t.Setenv("PORT", "99999")
	if _, err := config.Load(); err == nil {
		t.Fatalf("expected out-of-range port to fail")
	}

	setRequiredEnv(t)
	t.Setenv("PORT", "8080")
	t.Setenv("SESSION_IDLE_TTL", "40d")
	if _, err := config.Load(); err == nil {
		t.Fatalf("expected invalid duration format to fail")
	}

	setRequiredEnv(t)
	t.Setenv("SESSION_IDLE_TTL", "720h")
	t.Setenv("SESSION_MAX_TTL", "24h")
	if _, err := config.Load(); err == nil {
		t.Fatalf("expected idle TTL > max TTL to fail")
	}

	setRequiredEnv(t)
	t.Setenv("SESSION_IDLE_TTL", "")
	t.Setenv("SESSION_MAX_TTL", "")
	t.Setenv("INSTITUTION_TIMEZONE", "Local")
	if _, err := config.Load(); err == nil {
		t.Fatalf("expected INSTITUTION_TIMEZONE=Local to fail")
	}

	setRequiredEnv(t)
	t.Setenv("INSTITUTION_TIMEZONE", "Invalid/Zone")
	if _, err := config.Load(); err == nil {
		t.Fatalf("expected invalid INSTITUTION_TIMEZONE to fail")
	}

	setRequiredEnv(t)
	t.Setenv("INSTITUTION_TIMEZONE", "Asia/Kolkata")
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("expected valid INSTITUTION_TIMEZONE Asia/Kolkata, got %v", err)
	}
	if cfg.InstitutionTimezone != "Asia/Kolkata" || cfg.InstitutionLocation == nil || cfg.InstitutionLocation.String() != "Asia/Kolkata" {
		t.Fatalf("unexpected timezone config: tz=%q loc=%v", cfg.InstitutionTimezone, cfg.InstitutionLocation)
	}
}
