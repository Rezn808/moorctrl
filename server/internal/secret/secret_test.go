package secret

import (
	"strings"
	"testing"
)

func TestSealAndOpenRoundTrip(t *testing.T) {
	box, err := NewBox("0123456789abcdef0123456789abcdef")
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := box.Seal("sk-test-super-secret-value")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(sealed, "sk-test") {
		t.Fatal("ciphertext must not contain the plaintext")
	}
	// Two seals of the same value use different nonces.
	sealedAgain, _ := box.Seal("sk-test-super-secret-value")
	if sealedAgain == sealed {
		t.Fatal("sealing must be randomized")
	}
	opened, err := box.Open(sealed)
	if err != nil {
		t.Fatal(err)
	}
	if opened != "sk-test-super-secret-value" {
		t.Fatalf("unexpected plaintext: %q", opened)
	}
}

func TestOpenRejectsTamperingAndWrongKey(t *testing.T) {
	box, _ := NewBox("0123456789abcdef0123456789abcdef")
	sealed, _ := box.Seal("secret")
	// Flip one character in the encoded ciphertext.
	tampered := []byte(sealed)
	if tampered[len(tampered)-2] == 'A' {
		tampered[len(tampered)-2] = 'B'
	} else {
		tampered[len(tampered)-2] = 'A'
	}
	if _, err := box.Open(string(tampered)); err == nil {
		t.Fatal("tampered ciphertext must fail authentication")
	}
	other, _ := NewBox("another-secret-key-material-0000")
	if _, err := other.Open(sealed); err == nil {
		t.Fatal("ciphertext must not decrypt with a different key")
	}
	if _, err := box.Open("not-base64!!"); err == nil {
		t.Fatal("invalid encoding must be rejected")
	}
	if _, err := NewBox("short"); err == nil {
		t.Fatal("short key material must be rejected")
	}
	var nilBox *Box
	if _, err := nilBox.Seal("x"); err == nil {
		t.Fatal("nil box must fail closed")
	}
}

func TestGenerateKey(t *testing.T) {
	key, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	if len(key) != 64 {
		t.Fatalf("expected 64 hex characters, got %d", len(key))
	}
	if _, err := NewBox(key); err != nil {
		t.Fatalf("generated key must be usable: %v", err)
	}
}
