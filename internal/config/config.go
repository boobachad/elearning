package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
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
	defaultS3BucketLookup      = "auto"
	defaultMaxUploadBytes      = int64(200 * 1024 * 1024)
	defaultSessionIdleTTL      = 14 * 24 * time.Hour
	defaultSessionMaxTTL       = 30 * 24 * time.Hour
	defaultLogLevel            = slog.LevelInfo
	defaultInstitutionTimezone = "UTC"
	dotEnvFile                 = ".env"
)

// S3BucketLookup modes supported by portable S3 configuration.
const (
	S3BucketLookupAuto = "auto"
	S3BucketLookupPath = "path"
	S3BucketLookupDNS  = "dns"
)

// Config holds validated runtime configuration loaded from process environment and optional .env.
type Config struct {
	DatabaseURL         string
	GoogleClientID      string
	S3Endpoint          string
	S3PublicEndpoint    string
	S3Bucket            string
	S3AccessKey         string
	S3SecretKey         string
	S3Region            string
	S3UseSSL            bool
	S3PublicUseSSL      bool
	S3BucketLookup      string
	Port                int
	SessionCookieSecure bool
	SessionIdleTTL      time.Duration
	SessionMaxTTL       time.Duration
	LogLevel            slog.Level
	InstitutionTimezone string
	InstitutionLocation *time.Location
	MaxUploadBytes      int64
	TrustedProxies      []netip.Prefix
}

// LogValue redacts credentials and connection strings when Config is logged with slog.
func (c Config) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("database_url", "[REDACTED]"),
		slog.String("google_client_id", c.GoogleClientID),
		slog.String("s3_endpoint", c.S3Endpoint),
		slog.String("s3_public_endpoint", c.S3PublicEndpoint),
		slog.String("s3_bucket", c.S3Bucket),
		slog.String("s3_region", c.S3Region),
		slog.Bool("s3_use_ssl", c.S3UseSSL),
		slog.Bool("s3_public_use_ssl", c.S3PublicUseSSL),
		slog.String("s3_bucket_lookup", c.S3BucketLookup),
		slog.Int("port", c.Port),
		slog.Bool("session_cookie_secure", c.SessionCookieSecure),
		slog.Duration("session_idle_ttl", c.SessionIdleTTL),
		slog.Duration("session_max_ttl", c.SessionMaxTTL),
		slog.String("log_level", c.LogLevel.String()),
		slog.String("institution_timezone", c.InstitutionTimezone),
		slog.Int64("max_upload_bytes", c.MaxUploadBytes),
		slog.Int("trusted_proxies_count", len(c.TrustedProxies)),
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
		return LookupEnv(dotEnvValues, key)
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
		GoogleClientID: lookup("GOOGLE_CLIENT_ID"),
		S3Endpoint:     require("S3_ENDPOINT"),
		S3Bucket:       require("S3_BUCKET"),
		S3AccessKey:    require("S3_ACCESS_KEY"),
		S3SecretKey:    require("S3_SECRET_KEY"),
	}
	if len(missing) > 0 {
		return Config{}, fmt.Errorf("missing required environment variables: %s", strings.Join(missing, ", "))
	}

	cfg.S3PublicEndpoint = lookup("S3_PUBLIC_ENDPOINT")
	if cfg.S3PublicEndpoint == "" {
		cfg.S3PublicEndpoint = cfg.S3Endpoint
	}

	cfg.S3Region = lookup("S3_REGION")
	if cfg.S3Region == "" {
		cfg.S3Region = defaultS3Region
	}

	cfg.S3BucketLookup, err = parseS3BucketLookup(lookup("S3_BUCKET_LOOKUP"))
	if err != nil {
		return Config{}, err
	}

	cfg.Port, err = parsePort(lookup("PORT"))
	if err != nil {
		return Config{}, err
	}

	cfg.S3UseSSL, err = parseBoolOrDefault("S3_USE_SSL", lookup("S3_USE_SSL"), false)
	if err != nil {
		return Config{}, err
	}

	cfg.S3PublicUseSSL, err = parseBoolOrDefault("S3_PUBLIC_USE_SSL", lookup("S3_PUBLIC_USE_SSL"), cfg.S3UseSSL)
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

	cfg.MaxUploadBytes, err = parsePositiveInt64("MAX_UPLOAD_BYTES", lookup("MAX_UPLOAD_BYTES"), defaultMaxUploadBytes)
	if err != nil {
		return Config{}, err
	}

	cfg.TrustedProxies, err = parseTrustedProxies(lookup("TRUSTED_PROXIES"))
	if err != nil {
		return Config{}, err
	}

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

func parseS3BucketLookup(raw string) (string, error) {
	if raw == "" {
		return defaultS3BucketLookup, nil
	}
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case S3BucketLookupAuto:
		return S3BucketLookupAuto, nil
	case S3BucketLookupPath:
		return S3BucketLookupPath, nil
	case S3BucketLookupDNS:
		return S3BucketLookupDNS, nil
	default:
		return "", fmt.Errorf("invalid S3_BUCKET_LOOKUP %q: must be auto, path, or dns", raw)
	}
}

func parsePositiveInt64(key, raw string, fallback int64) (int64, error) {
	if raw == "" {
		return fallback, nil
	}
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || v <= 0 {
		return 0, fmt.Errorf("invalid %s %q: must be a positive integer", key, raw)
	}
	return v, nil
}

func parseTrustedProxies(raw string) ([]netip.Prefix, error) {
	if raw == "" {
		return nil, nil
	}
	parts := strings.Split(raw, ",")
	prefixes := make([]netip.Prefix, 0, len(parts))
	for _, part := range parts {
		token := strings.TrimSpace(part)
		if token == "" {
			continue
		}
		if strings.Contains(token, "/") {
			pfx, err := netip.ParsePrefix(token)
			if err != nil {
				return nil, fmt.Errorf("invalid TRUSTED_PROXIES CIDR %q: %w", token, err)
			}
			if pfx.Addr().Is4In6() {
				if pfx.Bits() < 96 {
					return nil, fmt.Errorf("invalid TRUSTED_PROXIES IPv4-mapped IPv6 CIDR %q: prefix length must be >= 96", token)
				}
				prefixes = append(prefixes, netip.PrefixFrom(pfx.Addr().Unmap(), pfx.Bits()-96).Masked())
				continue
			}
			prefixes = append(prefixes, pfx.Masked())
			continue
		}
		addr, err := netip.ParseAddr(token)
		if err != nil {
			return nil, fmt.Errorf("invalid TRUSTED_PROXIES IP %q: %w", token, err)
		}
		unmapped := addr.Unmap()
		prefixes = append(prefixes, netip.PrefixFrom(unmapped, unmapped.BitLen()))
	}
	return prefixes, nil
}

// LookupEnv returns the trimmed value of key from the process environment,
// falling back to dotEnv when unset or blank.
func LookupEnv(dotEnv map[string]string, key string) string {
	if val := strings.TrimSpace(os.Getenv(key)); val != "" {
		return val
	}
	return strings.TrimSpace(dotEnv[key])
}
