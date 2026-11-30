package middleware

import (
	"testing"
	"time"
)

func TestIssueAndParseToken(t *testing.T) {
	secret := "test-secret-value"
	token, err := IssueToken(secret, "cashier", "Rina", time.Hour)
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}
	claims, err := ParseToken(token, secret)
	if err != nil {
		t.Fatalf("parse token: %v", err)
	}
	if claims.Role != "CASHIER" {
		t.Fatalf("role = %q, want CASHIER", claims.Role)
	}
	if claims.Name != "Rina" {
		t.Fatalf("name = %q, want Rina", claims.Name)
	}
}

func TestParseTokenRejectsWrongSecret(t *testing.T) {
	token, err := IssueToken("secret-a", "OWNER", "Adit", time.Hour)
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}
	if _, err := ParseToken(token, "secret-b"); err == nil {
		t.Fatal("expected wrong-secret rejection")
	}
}

func TestParseTokenRejectsGarbage(t *testing.T) {
	if _, err := ParseToken("not-a-jwt", "secret"); err == nil {
		t.Fatal("expected garbage rejection")
	}
}
