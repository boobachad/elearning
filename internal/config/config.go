package config

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/joho/godotenv"
)

const (
	defaultPort                = 8080
	defaultS3Region            = "us-east-1"
	defaultSessionIdleTTL      = 14 * 24 * time.Hour
	defaultSessionMaxTTL       = 30 * 24 * time.Hour
	defaultLogLevel            = slog.LevelInfo
	defaultInstitutionTimezone = "UTC"
	dotEnvFile                 = ".env"
)

// Config holds validated runtime configuration loaded from process environment and optional .env.
type Config struct {
	DatabaseURL         string
	GoogleClientID      string
	S3Endpoint          string
	S3Bucket            string
	S3AccessKey         string
	S3SecretKey         string
	S3Region            string
	S3UseSSL            bool
	Port                int
	SessionCookieSecure bool
	SessionIdleTTL      time.Duration
	SessionMaxTTL       time.Duration
	LogLevel            slog.Level
	InstitutionTimezone string
	InstitutionLocation *time.Location
}

// LogValue redacts credentials and connection strings when Config is logged with slog.
func (c Config) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("database_url", "[REDACTED]"),
		slog.String("google_client_id", c.GoogleClientID),
		slog.String("s3_endpoint", c.S3Endpoint),
		slog.String("s3_bucket", c.S3Bucket),
		slog.String("s3_region", c.S3Region),
		slog.Bool("s3_use_ssl", c.S3UseSSL),
		slog.Int("port", c.Port),
		slog.Bool("session_cookie_secure", c.SessionCookieSecure),
		slog.Duration("session_idle_ttl", c.SessionIdleTTL),
		slog.Duration("session_max_ttl", c.SessionMaxTTL),
		slog.String("log_level", c.LogLevel.String()),
		slog.String("institution_timezone", c.InstitutionTimezone),
	)
}

// Load reads an optional .env file strictly when present, overlays process environment variables,
// and fails fast if any required field is missing or any typed field is invalid.
func Load() (Config, error) {
	dotEnvValues, err := ReadOptionalDotEnv(dotEnvFile)
	if err != nil {
		return Config{}, err
	}

	lookup := func(key string) string {
		if val := strings.TrimSpace(os.Getenv(key)); val != "" {
			return val
		}
		return strings.TrimSpace(dotEnvValues[key])
	}

	var missing []string
	require := func(key string) string {
		val := lookup(key)
		if val == "" {
			missing = append(missing, key)
		}
		return val
	}

	cfg := Config{
		DatabaseURL:    require("DATABASE_URL"),
		GoogleClientID: require("GOOGLE_CLIENT_ID"),
		S3Endpoint:     require("S3_ENDPOINT"),
		S3Bucket:       require("S3_BUCKET"),
		S3AccessKey:    require("S3_ACCESS_KEY"),
		S3SecretKey:    require("S3_SECRET_KEY"),
	}
	if len(missing) > 0 {
		return Config{}, fmt.Errorf("missing required environment variables: %s", strings.Join(missing, ", "))
	}

	cfg.S3Region = lookup("S3_REGION")
	if cfg.S3Region == "" {
		cfg.S3Region = defaultS3Region
	}

	cfg.Port, err = parsePort(lookup("PORT"))
	if err != nil {
		return Config{}, err
	}

	cfg.S3UseSSL, err = parseBoolOrDefault("S3_USE_SSL", lookup("S3_USE_SSL"), false)
	if err != nil {
		return Config{}, err
	}

	cfg.SessionCookieSecure, err = parseBoolOrDefault("SESSION_COOKIE_SECURE", lookup("SESSION_COOKIE_SECURE"), false)
	if err != nil {
		return Config{}, err
	}

	cfg.SessionIdleTTL, err = parsePositiveDuration("SESSION_IDLE_TTL", lookup("SESSION_IDLE_TTL"), defaultSessionIdleTTL)
	if err != nil {
		return Config{}, err
	}

	cfg.SessionMaxTTL, err = parsePositiveDuration("SESSION_MAX_TTL", lookup("SESSION_MAX_TTL"), defaultSessionMaxTTL)
	if err != nil {
		return Config{}, err
	}
	if cfg.SessionIdleTTL > cfg.SessionMaxTTL {
		return Config{}, fmt.Errorf("SESSION_IDLE_TTL (%s) must not exceed SESSION_MAX_TTL (%s)", cfg.SessionIdleTTL, cfg.SessionMaxTTL)
	}

	cfg.LogLevel, err = parseLogLevel(lookup("LOG_LEVEL"))
	if err != nil {
		return Config{}, err
	}

	tz, loc, err := parseInstitutionTimezone(lookup("INSTITUTION_TIMEZONE"))
	if err != nil {
		return Config{}, err
	}
	cfg.InstitutionTimezone = tz
	cfg.InstitutionLocation = loc

	return cfg, nil
}

// ReadOptionalDotEnv parses an optional dotenv file strictly if present and non-directory.
func ReadOptionalDotEnv(path string) (map[string]string, error) {
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("stat %s: %w", path, err)
	}
	if info.IsDir() {
		return nil, fmt.Errorf("%s is a directory, expected a file", path)
	}
	vals, err := godotenv.Read(path)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	return vals, nil
}

func parsePort(raw string) (int, error) {
	if raw == "" {
		return defaultPort, nil
	}
	port, err := strconv.Atoi(raw)
	if err != nil || port < 1 || port > 65535 {
		return 0, fmt.Errorf("invalid PORT %q: must be integer in 1..65535", raw)
	}
	return port, nil
}

func parseBoolOrDefault(key, raw string, fallback bool) (bool, error) {
	if raw == "" {
		return fallback, nil
	}
	v, err := strconv.ParseBool(raw)
	if err != nil {
		return false, fmt.Errorf("invalid %s %q: %w", key, raw, err)
	}
	return v, nil
}

func parsePositiveDuration(key, raw string, fallback time.Duration) (time.Duration, error) {
	if raw == "" {
		return fallback, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("invalid %s %q: must be a positive Go duration", key, raw)
	}
	return d, nil
}

func parseLogLevel(raw string) (slog.Level, error) {
	if raw == "" {
		return defaultLogLevel, nil
	}
	switch strings.ToLower(raw) {
	case "debug":
		return slog.LevelDebug, nil
	case "info":
		return slog.LevelInfo, nil
	case "warn", "warning":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return defaultLogLevel, fmt.Errorf("invalid LOG_LEVEL %q: must be debug, info, warn, or error", raw)
	}
}

func parseInstitutionTimezone(raw string) (string, *time.Location, error) {
	tz := raw
	if tz == "" {
		tz = defaultInstitutionTimezone
	}
	if strings.EqualFold(tz, "Local") {
		return "", nil, fmt.Errorf("invalid INSTITUTION_TIMEZONE %q: Local is not permitted; specify an explicit IANA timezone", raw)
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return "", nil, fmt.Errorf("invalid INSTITUTION_TIMEZONE %q: %w", tz, err)
	}
	return tz, loc, nil
}
