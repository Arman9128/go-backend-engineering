package identity

import (
	"strings"
	"testing"
)

func TestHashPasswordAndVerify(t *testing.T) {
	password := "correct-horse-battery-staple"

	hash, err := HashPassword(password)
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}

	if !strings.HasPrefix(hash, "$argon2id$v=19$") {
		t.Fatalf("unexpected hash format: %q", hash)
	}

	valid, err := VerifyPassword(password, hash)
	if err != nil {
		t.Fatalf("verify correct password: %v", err)
	}
	if !valid {
		t.Fatal("correct password was rejected")
	}

	valid, err = VerifyPassword("wrong-password", hash)
	if err != nil {
		t.Fatalf("verify incorrect password: %v", err)
	}
	if valid {
		t.Fatal("incorrect password was accepted")
	}
}

func TestHashPasswordUsesUniqueSalt(t *testing.T) {
	password := "same-password"

	first, err := HashPassword(password)
	if err != nil {
		t.Fatalf("hash first password: %v", err)
	}

	second, err := HashPassword(password)
	if err != nil {
		t.Fatalf("hash second password: %v", err)
	}

	if first == second {
		t.Fatal("identical passwords produced identical hashes")
	}
}

func TestVerifyPasswordRejectsInvalidHashes(t *testing.T) {
	tests := []struct {
		name string
		hash string
	}{
		{
			name: "empty hash",
			hash: "",
		},
		{
			name: "invalid format",
			hash: "not-a-password-hash",
		},
		{
			name: "unsupported algorithm",
			hash: "$bcrypt$v=19$m=65536,t=3,p=2$c2FsdHNhbHRzYWx0MTIzNA$c29tZWhhc2g=",
		},
		{
			name: "missing iterations",
			hash: "$argon2id$v=19$m=65536,p=2$c2FsdHNhbHRzYWx0MTIzNA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		},
		{
			name: "missing memory",
			hash: "$argon2id$v=19$t=3,p=2$c2FsdHNhbHRzYWx0MTIzNA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		},
		{
			name: "missing parallelism",
			hash: "$argon2id$v=19$m=65536,t=3$c2FsdHNhbHRzYWx0MTIzNA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		},
		{
			name: "duplicate memory parameter",
			hash: "$argon2id$v=19$m=65536,m=65536,t=3,p=2$c2FsdHNhbHRzYWx0MTIzNA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		},
		{
			name: "duplicate iterations parameter",
			hash: "$argon2id$v=19$m=65536,t=3,t=4,p=2$c2FsdHNhbHRzYWx0MTIzNA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		},
		{
			name: "duplicate parallelism parameter",
			hash: "$argon2id$v=19$m=65536,t=3,p=2,p=4$c2FsdHNhbHRzYWx0MTIzNA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		},
		{
			name: "excessive memory",
			hash: "$argon2id$v=19$m=999999999,t=3,p=2$c2FsdHNhbHRzYWx0MTIzNA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		},
		{
			name: "invalid salt",
			hash: "$argon2id$v=19$m=65536,t=3,p=2$invalid$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			valid, err := VerifyPassword("password", tt.hash)
			if err == nil {
				t.Fatal("expected invalid hash error")
			}
			if valid {
				t.Fatal("invalid hash was accepted")
			}
		})
	}
}
