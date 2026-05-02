package middleware

import (
	"strings"
	"testing"
)

func TestHashAndCheckPassword(t *testing.T) {
	hash, err := HashPassword("hunter2")
	if err != nil {
		t.Fatalf("HashPassword error: %v", err)
	}
	if hash == "hunter2" {
		t.Fatal("HashPassword returned plaintext")
	}
	if !CheckPassword("hunter2", hash) {
		t.Error("CheckPassword rejected the correct password")
	}
	if CheckPassword("wrong", hash) {
		t.Error("CheckPassword accepted a wrong password")
	}
	if CheckPassword("", hash) {
		t.Error("CheckPassword accepted empty password against real hash")
	}
}

func TestSessionTokenRoundTrip(t *testing.T) {
	mgr := NewShareSessionManager("super-secret-key")

	token := mgr.CreateSessionToken("share-abc")
	got, ok := mgr.ValidateSessionToken(token)
	if !ok {
		t.Fatal("ValidateSessionToken rejected freshly minted token")
	}
	if got != "share-abc" {
		t.Errorf("ValidateSessionToken returned %q, want %q", got, "share-abc")
	}
}

func TestSessionTokenTampered(t *testing.T) {
	mgr := NewShareSessionManager("super-secret-key")
	token := mgr.CreateSessionToken("share-abc")

	// Flip the last character; signature check should fail.
	tampered := token[:len(token)-1] + flipChar(token[len(token)-1])
	if _, ok := mgr.ValidateSessionToken(tampered); ok {
		t.Error("ValidateSessionToken accepted tampered token")
	}

	if _, ok := mgr.ValidateSessionToken("not-base64-!!!"); ok {
		t.Error("ValidateSessionToken accepted garbage input")
	}

	if _, ok := mgr.ValidateSessionToken(""); ok {
		t.Error("ValidateSessionToken accepted empty token")
	}
}

func TestSessionTokenWrongKey(t *testing.T) {
	signing := NewShareSessionManager("key-a")
	verifying := NewShareSessionManager("key-b")

	token := signing.CreateSessionToken("share-abc")
	if _, ok := verifying.ValidateSessionToken(token); ok {
		t.Error("Token signed with one key validated under a different key")
	}
}

func TestGenerateSecureTokenLength(t *testing.T) {
	for _, n := range []int{8, 16, 32, 64} {
		tok := GenerateSecureToken(n)
		if len(tok) != n {
			t.Errorf("GenerateSecureToken(%d) length = %d", n, len(tok))
		}
		// hex-encoded => only hex chars
		if strings.Trim(tok, "0123456789abcdef") != "" {
			t.Errorf("GenerateSecureToken(%d) returned non-hex characters: %q", n, tok)
		}
	}
}

func flipChar(b byte) string {
	if b == 'A' {
		return "B"
	}
	return "A"
}
