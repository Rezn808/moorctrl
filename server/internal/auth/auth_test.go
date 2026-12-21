package auth

import (
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

func TestPasswordHashing(t *testing.T) {
	hash, err := HashPassword("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if hash == "correct horse battery" || len(hash) < 20 {
		t.Fatalf("unexpected hash: %q", hash)
	}
	if !CheckPassword(hash, "correct horse battery") {
		t.Fatal("correct password must verify")
	}
	if CheckPassword(hash, "wrong password") {
		t.Fatal("wrong password must not verify")
	}
}

func TestTokenRoundTripAndTampering(t *testing.T) {
	svc := NewTokenService("test-secret-at-least-16-chars", time.Hour)
	userID := uuid.New()
	token, expires, err := svc.Generate(userID, "ops@example.com", uuid.New())
	if err != nil {
		t.Fatal(err)
	}
	if !expires.After(time.Now().Add(30 * time.Minute)) {
		t.Fatalf("unexpected expiry: %v", expires)
	}
	claims, err := svc.Validate(token)
	if err != nil {
		t.Fatal(err)
	}
	if claims.UserID != userID || claims.Email != "ops@example.com" {
		t.Fatalf("unexpected claims: %+v", claims)
	}
	if _, err := svc.Validate(token + "x"); err == nil {
		t.Fatal("tampered token must be rejected")
	}
	other := NewTokenService("a-different-secret-value-123", time.Hour)
	if _, err := other.Validate(token); err == nil {
		t.Fatal("token signed with another secret must be rejected")
	}
}

func TestExpiredTokenRejected(t *testing.T) {
	secret := "test-secret-at-least-16-chars"
	svc := NewTokenService(secret, time.Hour)
	now := time.Now().UTC()
	expired := jwt.NewWithClaims(jwt.SigningMethodHS256, &Claims{
		UserID: uuid.New(), Email: "ops@example.com",
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(now.Add(-time.Minute)),
			IssuedAt:  jwt.NewNumericDate(now.Add(-time.Hour)),
		},
	})
	signed, err := expired.SignedString([]byte(secret))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Validate(signed); err == nil {
		t.Fatal("expired token must be rejected")
	}
	// A token signed with another HMAC algorithm must be rejected as well.
	none := jwt.NewWithClaims(jwt.SigningMethodHS384, &Claims{UserID: uuid.New(), Email: "ops@example.com"})
	otherSigned, err := none.SignedString([]byte(secret))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Validate(otherSigned); err == nil {
		t.Fatal("HS384 token must be rejected when HS256 is required")
	}
}
