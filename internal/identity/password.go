package identity

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/crypto/argon2"
)

const (
	argonMemory      uint32 = 64 * 1024
	argonIterations  uint32 = 3
	argonParallelism uint8  = 2
	argonSaltLength         = 16
	argonKeyLength          = 32
)

func HashPassword(password string) (string, error) {
	salt := make([]byte, argonSaltLength)

	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate password salt: %w", err)
	}

	hash := argon2.IDKey(
		[]byte(password),
		salt,
		argonIterations,
		argonMemory,
		argonParallelism,
		argonKeyLength,
	)

	encodedSalt := base64.RawStdEncoding.EncodeToString(salt)
	encodedHash := base64.RawStdEncoding.EncodeToString(hash)

	return fmt.Sprintf(
		"$argon2id$v=19$m=%d,t=%d,p=%d$%s$%s",
		argonMemory,
		argonIterations,
		argonParallelism,
		encodedSalt,
		encodedHash,
	), nil
}

func VerifyPassword(password, encodedHash string) (bool, error) {
	parts := strings.Split(encodedHash, "$")
	if len(parts) != 6 ||
		parts[1] != "argon2id" ||
		parts[2] != "v=19" {
		return false, fmt.Errorf("invalid password hash format")
	}

	var memory uint64
	var iterations uint64
	var parallelism uint64

	var hasMemory bool
	var hasIterations bool
	var hasParallelism bool

	for _, parameter := range strings.Split(parts[3], ",") {
		keyValue := strings.SplitN(parameter, "=", 2)
		if len(keyValue) != 2 || keyValue[0] == "" || keyValue[1] == "" {
			return false, fmt.Errorf("invalid Argon2 parameter")
		}

		value, err := strconv.ParseUint(keyValue[1], 10, 32)
		if err != nil {
			return false, fmt.Errorf("invalid Argon2 parameter: %w", err)
		}

		switch keyValue[0] {
		case "m":
			if hasMemory {
				return false, fmt.Errorf("duplicate Argon2 memory parameter")
			}
			memory = value
			hasMemory = true
		case "t":
			if hasIterations {
				return false, fmt.Errorf("duplicate Argon2 iterations parameter")
			}
			iterations = value
			hasIterations = true
		case "p":
			if hasParallelism {
				return false, fmt.Errorf("duplicate Argon2 parallelism parameter")
			}
			parallelism = value
			hasParallelism = true
		default:
			return false, fmt.Errorf("unknown Argon2 parameter")
		}
	}

	if !hasMemory || !hasIterations || !hasParallelism {
		return false, fmt.Errorf("missing Argon2 parameter")
	}

	if memory < 8*parallelism ||
		memory > 256*1024 ||
		iterations == 0 ||
		iterations > 10 ||
		parallelism == 0 ||
		parallelism > 8 {
		return false, fmt.Errorf("Argon2 parameters outside allowed limits")
	}

	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(salt) != argonSaltLength {
		return false, fmt.Errorf("invalid password salt")
	}

	expectedHash, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(expectedHash) != argonKeyLength {
		return false, fmt.Errorf("invalid password hash")
	}

	actualHash := argon2.IDKey(
		[]byte(password),
		salt,
		uint32(iterations),
		uint32(memory),
		uint8(parallelism),
		uint32(len(expectedHash)),
	)

	return subtle.ConstantTimeCompare(actualHash, expectedHash) == 1, nil
}
