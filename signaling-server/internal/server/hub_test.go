package server

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/pocketpc/signaling-server/internal/protocol"
	"github.com/pocketpc/signaling-server/internal/turn"
)

func dialAndAuth(t *testing.T, wsURL, deviceType string) (*websocket.Conn, string, ed25519.PrivateKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("keygen: %v", err)
	}
	devID := protocol.DeriveDeviceID(pub)

	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}

	var chEnv protocol.Envelope
	if err := conn.ReadJSON(&chEnv); err != nil {
		t.Fatalf("read challenge: %v", err)
	}
	if chEnv.Type != protocol.TypeAuthChallenge {
		t.Fatalf("expected auth_challenge, got %s", chEnv.Type)
	}
	var ch protocol.AuthChallengePayload
	_ = json.Unmarshal(chEnv.Payload, &ch)

	ts := time.Now().Unix()
	nonce := "nonce-123456"
	sig := ed25519.Sign(priv, protocol.AuthSigningString(ch.Challenge, devID, ts, nonce))

	respPayload, _ := json.Marshal(protocol.AuthResponsePayload{
		DeviceID:   devID,
		PublicKey:  base64.StdEncoding.EncodeToString(pub),
		DeviceType: deviceType,
		Challenge:  ch.Challenge,
		Timestamp:  ts,
		Nonce:      nonce,
		Signature:  base64.StdEncoding.EncodeToString(sig),
	})
	if err := conn.WriteJSON(protocol.Envelope{
		Type:    protocol.TypeAuthResponse,
		Payload: respPayload,
	}); err != nil {
		t.Fatalf("write auth_response: %v", err)
	}

	var okEnv protocol.Envelope
	if err := conn.ReadJSON(&okEnv); err != nil {
		t.Fatalf("read auth_ok: %v", err)
	}
	if okEnv.Type != protocol.TypeAuthOK {
		t.Fatalf("expected auth_ok, got %s (%s)", okEnv.Type, string(okEnv.Payload))
	}
	return conn, devID, priv
}

func TestSignalingAuthAndRelay(t *testing.T) {
	hub := NewHub(nil, turn.Config{
		STUNURLs:   []string{"stun:stun.example.org:3478"},
		TURNURLs:   []string{"turn:turn.example.org:3478"},
		TURNSecret: "test-secret",
		TTLSeconds: 3600,
	})
	srv := httptest.NewServer(hub.Handler())
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"

	agentConn, agentID, _ := dialAndAuth(t, wsURL, "agent")
	defer agentConn.Close()

	clientConn, clientID, _ := dialAndAuth(t, wsURL, "client")
	defer clientConn.Close()

	// Client sends pair_request with spoofed From; server must overwrite From with clientID.
	err := clientConn.WriteJSON(protocol.Envelope{
		Type:    protocol.TypePairRequest,
		ID:      "req-1",
		From:    "spoofed-id",
		To:      agentID,
		Payload: json.RawMessage(`{"hello":"world"}`),
	})
	if err != nil {
		t.Fatalf("send pair_request: %v", err)
	}

	var relayed protocol.Envelope
	if err := agentConn.ReadJSON(&relayed); err != nil {
		t.Fatalf("agent read: %v", err)
	}
	if relayed.From != clientID {
		t.Fatalf("expected From=%s, got %s", clientID, relayed.From)
	}
	if relayed.Type != protocol.TypePairRequest || relayed.ID != "req-1" {
		t.Fatalf("unexpected relayed envelope: %+v", relayed)
	}
}

func TestSignalingRejectsInvalidSignature(t *testing.T) {
	hub := NewHub(nil, turn.Config{})
	srv := httptest.NewServer(hub.Handler())
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()

	var chEnv protocol.Envelope
	_ = conn.ReadJSON(&chEnv)
	var ch protocol.AuthChallengePayload
	_ = json.Unmarshal(chEnv.Payload, &ch)

	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	devID := protocol.DeriveDeviceID(pub)
	badSig := make([]byte, ed25519.SignatureSize)

	respPayload, _ := json.Marshal(protocol.AuthResponsePayload{
		DeviceID:   devID,
		PublicKey:  base64.StdEncoding.EncodeToString(pub),
		DeviceType: "client",
		Challenge:  ch.Challenge,
		Timestamp:  time.Now().Unix(),
		Nonce:      "n1",
		Signature:  base64.StdEncoding.EncodeToString(badSig),
	})
	_ = conn.WriteJSON(protocol.Envelope{Type: protocol.TypeAuthResponse, Payload: respPayload})

	var errEnv protocol.Envelope
	if err := conn.ReadJSON(&errEnv); err != nil {
		t.Fatalf("expected auth_error json, got err: %v", err)
	}
	if errEnv.Type != protocol.TypeAuthError {
		t.Fatalf("expected auth_error, got %s", errEnv.Type)
	}
}
