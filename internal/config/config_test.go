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
	// Clear optional env vars so parent shell environment never pollutes defaults.
	for _, k := range []string{
		"PORT",
		"S3_REGION",
		"S3_USE_SSL",
		"S3_PUBLIC_ENDPOINT",
		"S3_PUBLIC_USE_SSL",
		"S3_BUCKET_LOOKUP",
		"SESSION_COOKIE_SECURE",
		"SESSION_IDLE_TTL",
		"SESSION_MAX_TTL",
		"INSTITUTION_TIMEZONE",
		"LOG_LEVEL",
		"MAX_UPLOAD_BYTES",
		"TRUSTED_PROXIES",
	} {
		t.Setenv(k, "")
	}
	t.Setenv("DATABASE_URL", "postgres://elearn:pass@localhost:5432/elearn?sslmode=disable")
	t.Setenv("GOOGLE_CLIENT_ID", "client-id.apps.googleusercontent.com")
	t.Setenv("S3_ENDPOINT", "localhost:9000")
	t.Setenv("S3_BUCKET", "elearn")
	t.Setenv("S3_ACCESS_KEY", "seaweedadmin")
	t.Setenv("S3_SECRET_KEY", "seaweedadmin_dev_password")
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
	if cfg.S3PublicEndpoint != cfg.S3Endpoint {
		t.Fatalf("expected S3PublicEndpoint to default to %q, got %q", cfg.S3Endpoint, cfg.S3PublicEndpoint)
	}
	if cfg.S3PublicUseSSL != cfg.S3UseSSL {
		t.Fatalf("expected S3PublicUseSSL to default to %v, got %v", cfg.S3UseSSL, cfg.S3PublicUseSSL)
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
	if cfg.S3BucketLookup != config.S3BucketLookupAuto {
		t.Fatalf("expected default S3BucketLookup auto, got %q", cfg.S3BucketLookup)
	}
	if cfg.MaxUploadBytes != 200*1024*1024 {
		t.Fatalf("expected default MaxUploadBytes 200 MiB, got %d", cfg.MaxUploadBytes)
	}
	if len(cfg.TrustedProxies) != 0 {
		t.Fatalf("expected empty default TrustedProxies, got %v", cfg.TrustedProxies)
	}
}

func TestLoadAllowsEmptyGoogleClientID(t *testing.T) {
	t.Chdir(t.TempDir())
	setRequiredEnv(t)
	t.Setenv("GOOGLE_CLIENT_ID", "   ")

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("expected empty GOOGLE_CLIENT_ID to succeed, got %v", err)
	}
	if cfg.GoogleClientID != "" {
		t.Fatalf("expected trimmed empty GoogleClientID, got %q", cfg.GoogleClientID)
	}
}

func TestLoadFailsOnMissingRequiredEnv(t *testing.T) {
	required := []string{
		"DATABASE_URL",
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
	setRequiredEnv(t)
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

	setRequiredEnv(t)
	t.Setenv("S3_ENDPOINT", "seaweedfs:8333")
	t.Setenv("S3_PUBLIC_ENDPOINT", "127.0.0.1:8333")
	t.Setenv("S3_PUBLIC_USE_SSL", "true")
	cfg, err = config.Load()
	if err != nil {
		t.Fatalf("expected valid S3_PUBLIC_ENDPOINT config, got %v", err)
	}
	if cfg.S3Endpoint != "seaweedfs:8333" || cfg.S3PublicEndpoint != "127.0.0.1:8333" || !cfg.S3PublicUseSSL {
		t.Fatalf("unexpected S3 public config: %+v", cfg)
	}

	setRequiredEnv(t)
	t.Setenv("S3_PUBLIC_ENDPOINT", "")
	t.Setenv("S3_PUBLIC_USE_SSL", "")
	t.Setenv("INSTITUTION_TIMEZONE", "UTC")
	t.Setenv("S3_BUCKET_LOOKUP", "invalid")
	if _, err := config.Load(); err == nil {
		t.Fatalf("expected invalid S3_BUCKET_LOOKUP to fail")
	}

	setRequiredEnv(t)
	t.Setenv("S3_BUCKET_LOOKUP", "PATH")
	t.Setenv("MAX_UPLOAD_BYTES", "10485760")
	t.Setenv("TRUSTED_PROXIES", "10.0.0.0/8, 192.168.1.5")
	cfg, err = config.Load()
	if err != nil {
		t.Fatalf("expected valid S3_BUCKET_LOOKUP/MAX_UPLOAD_BYTES/TRUSTED_PROXIES, got %v", err)
	}
	if cfg.S3BucketLookup != config.S3BucketLookupPath || cfg.MaxUploadBytes != 10485760 || len(cfg.TrustedProxies) != 2 {
		t.Fatalf("unexpected parsed security/upload config: %+v", cfg)
	}

	setRequiredEnv(t)
	t.Setenv("MAX_UPLOAD_BYTES", "0")
	if _, err := config.Load(); err == nil {
		t.Fatalf("expected MAX_UPLOAD_BYTES=0 to fail")
	}

	setRequiredEnv(t)
	t.Setenv("MAX_UPLOAD_BYTES", "")
	t.Setenv("TRUSTED_PROXIES", "not-an-ip")
	if _, err := config.Load(); err == nil {
		t.Fatalf("expected invalid TRUSTED_PROXIES to fail")
	}
}
