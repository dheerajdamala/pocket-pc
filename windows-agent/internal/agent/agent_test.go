package agent

import (
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/pocketpc/windows-agent/internal/identity"
	"github.com/pocketpc/windows-agent/internal/pairing"
	"github.com/pocketpc/windows-agent/internal/signaling"
)

func TestPairingAndRevocationFlow(t *testing.T) {
	dir := t.TempDir()
	ag, err := New(Config{
		DataDir:      dir,
		DeviceName:   "TestLaptop",
		SignalingURL: "ws://127.0.0.1:8443/ws",
	}, nil)
	if err != nil {
		t.Fatalf("agent.New: %v", err)
	}

	qr, _, err := ag.CreatePairingQR(2 * time.Minute)
	if err != nil {
		t.Fatalf("CreatePairingQR: %v", err)
	}

	// Simulate Android client generating keypair and signing PairRequest
	clientPub, clientPriv, _ := ed25519.GenerateKey(rand.Reader)
	clientID := identity.DeriveDeviceID(clientPub)
	clientPubB64 := base64.StdEncoding.EncodeToString(clientPub)
	secretBytes, _ := base64.RawURLEncoding.DecodeString(qr.PairingSecret)

	ts := time.Now().Unix()
	nonce := "nonce-abc"
	mac := hmac.New(sha256.New, secretBytes)
	mac.Write([]byte(fmt.Sprintf("%s|%s|%d|%s", qr.PairingID, clientID, ts, nonce)))
	hmacProof := base64.StdEncoding.EncodeToString(mac.Sum(nil))

	signMsg := []byte(fmt.Sprintf("pocketpc-pair-v1|%s|%s|%d|%s", qr.PairingID, clientID, ts, nonce))
	sig := base64.StdEncoding.EncodeToString(ed25519.Sign(clientPriv, signMsg))

	req := pairing.PairRequest{
		PairingID:  qr.PairingID,
		DeviceID:   clientID,
		DeviceName: "Pixel 9 Pro",
		PublicKey:  clientPubB64,
		Timestamp:  ts,
		Nonce:      nonce,
		HMACProof:  hmacProof,
		Signature:  sig,
	}
	reqBytes, _ := json.Marshal(req)

	// Handle pair_request
	ag.handlePairRequest(signaling.Envelope{
		Type:    "pair_request",
		ID:      "1",
		From:    clientID,
		Payload: reqBytes,
	})

	dev, ok := ag.Allowlist().IsAuthorized(clientID)
	if !ok || dev.DeviceName != "Pixel 9 Pro" {
		t.Fatalf("expected client to be authorized in allowlist, got ok=%v dev=%+v", ok, dev)
	}

	// Single-use check: replaying the same pair_request must fail
	if _, err := ag.pairing.VerifyRequest(req, "TestLaptop", time.Now()); err == nil {
		t.Fatal("expected single-use pairing session to reject replay")
	}

	// Revocation check
	revoked, err := ag.Allowlist().Revoke(clientID)
	if err != nil || !revoked {
		t.Fatalf("expected revoke to succeed, revoked=%v err=%v", revoked, err)
	}
	if _, ok := ag.Allowlist().IsAuthorized(clientID); ok {
		t.Fatal("expected revoked device to be unauthorized")
	}
}
