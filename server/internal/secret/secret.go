// Package secret encrypts small secrets (provider API keys) at rest with
// AES-256-GCM. Key material is stretched to 32 bytes with SHA-256.
package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"strings"
)

// Box seals and opens secrets with AES-256-GCM.
type Box struct {
	aead cipher.AEAD
}

// NewBox builds a Box from arbitrary key material. The material should be at
// least 16 characters of high-entropy data (for example `openssl rand -hex 32`).
func NewBox(keyMaterial string) (*Box, error) {
	material := strings.TrimSpace(keyMaterial)
	if len(material) < 16 {
		return nil, errors.New("encryption key material must be at least 16 characters")
	}
	key := sha256.Sum256([]byte(material))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Box{aead: aead}, nil
}

// Seal encrypts plaintext and returns base64(nonce || ciphertext).
func (b *Box) Seal(plaintext string) (string, error) {
	if b == nil || b.aead == nil {
		return "", errors.New("secret box is not configured")
	}
	nonce := make([]byte, b.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	sealed := b.aead.Seal(nonce, nonce, []byte(plaintext), nil)
	return base64.StdEncoding.EncodeToString(sealed), nil
}

// Open decrypts a value produced by Seal.
func (b *Box) Open(encoded string) (string, error) {
	if b == nil || b.aead == nil {
		return "", errors.New("secret box is not configured")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(encoded))
	if err != nil {
		return "", errors.New("invalid ciphertext encoding")
	}
	nonceSize := b.aead.NonceSize()
	if len(raw) <= nonceSize {
		return "", errors.New("ciphertext is too short")
	}
	plain, err := b.aead.Open(nil, raw[:nonceSize], raw[nonceSize:], nil)
	if err != nil {
		return "", errors.New("ciphertext could not be decrypted")
	}
	return string(plain), nil
}

// GenerateKey returns 32 random bytes as a hex string, suitable for
// MOORCTL_SECRET_KEY.
func GenerateKey() (string, error) {
	buf := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}
