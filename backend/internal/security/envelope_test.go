package security

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"testing"
	"time"
)

func encryptTestPayload(t *testing.T, ticket, fp string, env DispatchEnvelope) string {
	t.Helper()
	plain, err := json.Marshal(env)
	if err != nil {
		t.Fatal(err)
	}
	key := sha256.Sum256([]byte(ticket + "|" + fp + "|" + EnvelopePepper))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	iv := make([]byte, 12)
	_, _ = rand.Read(iv)
	ct := gcm.Seal(nil, iv, plain, []byte(ticket))
	return base64.StdEncoding.EncodeToString(append(iv, ct...))
}

func TestChannelGuardRoundTripAndAntiReplay(t *testing.T) {
	guard := NewChannelGuard("unit-test-salt")
	ip := "210.32.142.88"
	fp := "client-fp-abcdef123456"

	ticket, _ := guard.IssueTicket(ip, fp, 10*time.Minute)
	cipherB64 := encryptTestPayload(t, ticket, fp, DispatchEnvelope{
		Op:    "t.add",
		Ts:    time.Now().UnixMilli(),
		Nonce: "nonce-unique-12345678",
		Data:  json.RawMessage(`{"name":"新老师"}`),
	})

	env, err := guard.OpenEnvelope(ticket, cipherB64, ip, fp)
	if err != nil {
		t.Fatalf("expected valid envelope, got error: %v", err)
	}
	if env.Op != "t.add" {
		t.Fatalf("unexpected op: %s", env.Op)
	}

	// Replay with identical nonce must fail
	if _, err := guard.OpenEnvelope(ticket, cipherB64, ip, fp); err == nil {
		t.Fatal("expected replay to be rejected")
	}

	// Ticket bound to different IP must fail
	cipher2 := encryptTestPayload(t, ticket, fp, DispatchEnvelope{
		Op:    "t.add",
		Ts:    time.Now().UnixMilli(),
		Nonce: "nonce-unique-87654321",
		Data:  json.RawMessage(`{"name":"新老师"}`),
	})
	if _, err := guard.OpenEnvelope(ticket, cipher2, "10.0.0.1", fp); err == nil {
		t.Fatal("expected IP mismatch to be rejected")
	}
}
