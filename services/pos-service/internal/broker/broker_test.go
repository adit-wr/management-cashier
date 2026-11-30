package broker

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func signBody(t *testing.T, body []byte, key string) string {
	t.Helper()
	sum := sha256.Sum256(body)
	claims := jwt.MapClaims{
		"iss":  "Upstash",
		"sub":  "https://kasa.example/api/v1/events",
		"body": base64.RawURLEncoding.EncodeToString(sum[:]),
		"exp":  time.Now().Add(5 * time.Minute).Unix(),
		"nbf":  time.Now().Add(-time.Minute).Unix(),
	}
	signed, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(key))
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	return signed
}

func TestVerifyQStashSignature(t *testing.T) {
	body := []byte(`{"event_type":"TransactionCompleted"}`)
	sig := signBody(t, body, "current-key")

	if err := VerifyQStashSignature(body, sig, "current-key", "next-key"); err != nil {
		t.Fatalf("expected valid signature: %v", err)
	}
	if err := VerifyQStashSignature(body, sig, "wrong-key", "next-key"); err == nil {
		t.Fatal("expected invalid signature for wrong key")
	}
	if err := VerifyQStashSignature([]byte(`{"tampered":true}`), sig, "current-key", "next-key"); err == nil {
		t.Fatal("expected body tamper rejection")
	}
}

func TestVerifyQStashSignatureAcceptsNextKey(t *testing.T) {
	body := []byte(`{"event_type":"TransactionVoided"}`)
	sig := signBody(t, body, "rotating-next")
	if err := VerifyQStashSignature(body, sig, "old-current", "rotating-next"); err != nil {
		t.Fatalf("expected next-key rotation to verify: %v", err)
	}
}

func TestEventJSONRoundTrip(t *testing.T) {
	evt := Event{
		EventID: "e1", TraceID: "t1", EventType: "TransactionCompleted",
		OccurredAt: "2026-11-30T08:00:00Z", OutletID: "outlet-main-01",
		Payload: json.RawMessage(`{"total_amount":50000}`),
	}
	raw, err := json.Marshal(evt)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var back Event
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if back.EventID != evt.EventID || back.EventType != evt.EventType {
		t.Fatalf("round trip mismatch: %+v", back)
	}
}
