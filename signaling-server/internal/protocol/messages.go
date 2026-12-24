package protocol

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
)

const (
	TypeAuthChallenge    = "auth_challenge"
	TypeAuthResponse     = "auth_response"
	TypeAuthOK           = "auth_ok"
	TypeAuthError        = "auth_error"
	TypePairRequest      = "pair_request"
	TypePairAck          = "pair_ack"
	TypePairReject       = "pair_reject"
	TypeSessionOffer     = "session_offer"
	TypeSessionAnswer    = "session_answer"
	TypeSessionReject    = "session_reject"
	TypeICECandidate     = "ice_candidate"
	TypeSessionTerminate = "session_terminate"
	TypePeerStatus       = "peer_status"
	TypePing             = "ping"
	TypePong             = "pong"
	TypeError            = "error"
)

// Envelope is the top-level WebSocket JSON frame exchanged via signaling.
type Envelope struct {
	Type      string          `json:"type"`
	ID        string          `json:"id,omitempty"`
	From      string          `json:"from,omitempty"`
	To        string          `json:"to,omitempty"`
	Timestamp int64           `json:"timestamp,omitempty"`
	Nonce     string          `json:"nonce,omitempty"`
	Signature string          `json:"signature,omitempty"`
	Payload   json.RawMessage `json:"payload,omitempty"`
}

type AuthChallengePayload struct {
	Challenge string `json:"challenge"`
	Timestamp int64  `json:"timestamp"`
}

type AuthResponsePayload struct {
	DeviceID   string `json:"device_id"`
	PublicKey  string `json:"public_key"`
	DeviceType string `json:"device_type"` // "agent" or "client"
	DeviceName string `json:"device_name,omitempty"`
	Challenge  string `json:"challenge"`
	Timestamp  int64  `json:"timestamp"`
	Nonce      string `json:"nonce"`
	Signature  string `json:"signature"`
}

type ICEServer struct {
	URLs       []string `json:"urls"`
	Username   string   `json:"username,omitempty"`
	Credential string   `json:"credential,omitempty"`
}

type AuthOKPayload struct {
	DeviceID   string      `json:"device_id"`
	ICEServers []ICEServer `json:"ice_servers,omitempty"`
	ServerTime int64       `json:"server_time"`
}

type ErrorPayload struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type PeerStatusPayload struct {
	DeviceID string `json:"device_id"`
	Online   bool   `json:"online"`
}

// DeriveDeviceID computes Base64URL-no-padding(SHA-256(rawPublicKey)).
func DeriveDeviceID(pubKey ed25519.PublicKey) string {
	sum := sha256.Sum256(pubKey)
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// AuthSigningString builds the canonical string signed during WebSocket authentication.
func AuthSigningString(challenge, deviceID string, timestamp int64, nonce string) []byte {
	return []byte(fmt.Sprintf("pocketpc-auth-v1|%s|%s|%d|%s", challenge, deviceID, timestamp, nonce))
}

// VerifyAuthResponse validates device_id binding and Ed25519 signature.
func VerifyAuthResponse(resp AuthResponsePayload, expectedChallenge string) error {
	if resp.Challenge != expectedChallenge {
		return fmt.Errorf("challenge mismatch")
	}
	if resp.DeviceType != "agent" && resp.DeviceType != "client" {
		return fmt.Errorf("invalid device_type")
	}
	pubBytes, err := base64.StdEncoding.DecodeString(resp.PublicKey)
	if err != nil || len(pubBytes) != ed25519.PublicKeySize {
		return fmt.Errorf("invalid public_key")
	}
	pubKey := ed25519.PublicKey(pubBytes)
	if DeriveDeviceID(pubKey) != resp.DeviceID {
		return fmt.Errorf("device_id does not match public_key")
	}
	sigBytes, err := base64.StdEncoding.DecodeString(resp.Signature)
	if err != nil || len(sigBytes) != ed25519.SignatureSize {
		return fmt.Errorf("invalid signature format")
	}
	msg := AuthSigningString(resp.Challenge, resp.DeviceID, resp.Timestamp, resp.Nonce)
	if !ed25519.Verify(pubKey, msg, sigBytes) {
		return fmt.Errorf("signature verification failed")
	}
	return nil
}
