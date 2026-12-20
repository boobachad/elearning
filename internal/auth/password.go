package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

const (
	// OWASP minimum Argon2id parameters (19 MiB, 2 iterations, 1 thread).
	argon2MemoryKiB uint32 = 19456
	argon2Time      uint32 = 2
	argon2Threads   uint8  = 1
	argon2SaltLen          = 16
	argon2KeyLen    uint32 = 32

	// Strict upper bounds enforced during verification to prevent OOM/CPU DoS.
	maxArgon2MemoryKiB uint32 = 262144 // 256 MiB
	maxArgon2Time      uint32 = 10
	maxArgon2Threads   uint64 = 8
	maxArgon2KeyLen           = 64

	MinPasswordLength = 12
	MaxPasswordLength = 256
)

// Fixed valid PHC hash used solely for constant-time work when an account has no password.
const dummyArgon2Hash = "$argon2id$v=19$m=19456,t=2,p=1$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"

// HashPassword hashes password using OWASP-compliant Argon2id parameters and a CSPRNG salt.
func HashPassword(password string) (string, error) {
	if strings.TrimSpace(password) == "" {
		return "", badRequestError(ErrCodeWeakPassword, fmt.Sprintf("Password must be at least %d characters", MinPasswordLength))
	}
	length := utf8.RuneCountInString(password)
	if length < MinPasswordLength {
		return "", badRequestError(ErrCodeWeakPassword, fmt.Sprintf("Password must be at least %d characters", MinPasswordLength))
	}
	if length > MaxPasswordLength {
		return "", badRequestError(ErrCodeWeakPassword, fmt.Sprintf("Password must not exceed %d characters", MaxPasswordLength))
	}

	salt := make([]byte, argon2SaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate password salt: %w", err)
	}

	key := argon2.IDKey([]byte(password), salt, argon2Time, argon2MemoryKiB, argon2Threads, argon2KeyLen)
	encodedSalt := base64.RawStdEncoding.EncodeToString(salt)
	encodedKey := base64.RawStdEncoding.EncodeToString(key)

	return fmt.Sprintf(
		"$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version,
		argon2MemoryKiB,
		argon2Time,
		argon2Threads,
		encodedSalt,
		encodedKey,
	), nil
}

// VerifyPassword verifies password against a PHC-formatted Argon2id hash in constant time.
func VerifyPassword(password, encodedHash string) (bool, error) {
	if utf8.RuneCountInString(password) > MaxPasswordLength {
		return false, nil
	}

	parts := strings.Split(encodedHash, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false, errors.New("unsupported password hash format")
	}

	if parts[2] != fmt.Sprintf("v=%d", argon2.Version) {
		return false, errors.New("unsupported argon2 version")
	}

	memory, iterations, threads, err := parseArgon2Params(parts[3])
	if err != nil {
		return false, err
	}

	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(salt) == 0 {
		return false, errors.New("decode argon2 salt")
	}

	expectedKey, err := base64.RawStdEncoding.DecodeString(parts[5])
	keyLen := len(expectedKey)
	if err != nil || keyLen <= 0 || keyLen > maxArgon2KeyLen {
		return false, errors.New("decode argon2 digest")
	}

	derivedKey := argon2.IDKey([]byte(password), salt, iterations, memory, threads, uint32(keyLen))
	return subtle.ConstantTimeCompare(derivedKey, expectedKey) == 1, nil
}

func parseArgon2Params(raw string) (memory, iterations uint32, threads uint8, err error) {
	for kv := range strings.SplitSeq(raw, ",") {
		pair := strings.SplitN(kv, "=", 2)
		if len(pair) != 2 {
			return 0, 0, 0, errors.New("malformed argon2 parameters")
		}
		val, parseErr := strconv.ParseUint(pair[1], 10, 32)
		if parseErr != nil || val == 0 {
			return 0, 0, 0, errors.New("invalid argon2 parameter value")
		}
		switch pair[0] {
		case "m":
			if val > uint64(maxArgon2MemoryKiB) {
				return 0, 0, 0, errors.New("argon2 memory parameter exceeds maximum")
			}
			memory = uint32(val)
		case "t":
			if val > uint64(maxArgon2Time) {
				return 0, 0, 0, errors.New("argon2 iterations parameter exceeds maximum")
			}
			iterations = uint32(val)
		case "p":
			if val > maxArgon2Threads {
				return 0, 0, 0, errors.New("invalid argon2 parallelism")
			}
			threads = uint8(val)
		default:
			return 0, 0, 0, errors.New("unknown argon2 parameter")
		}
	}
	if memory == 0 || iterations == 0 || threads == 0 {
		return 0, 0, 0, errors.New("incomplete argon2 parameters")
	}
	return memory, iterations, threads, nil
}
