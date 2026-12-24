package pairing

import (
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	qrcode "github.com/skip2/go-qrcode"
	"github.com/pocketpc/windows-agent/internal/identity"
)

const DefaultTTL = 120 * time.Second

type QRPayload struct {
	Version       int    `json:"v"`
	PairingID     string `json:"pairing_id"`
	PairingSecret string `json:"pairing_secret"`
	AgentID       string `json:"agent_id"`
	AgentName     string `json:"agent_name"`
	AgentPubKey   string `json:"agent_pub_key"`
	SignalingURL  string `json:"signaling_url"`
	ExpiresAt     int64  `json:"expires_at"`
}

type PairRequest struct {
	PairingID  string `json:"pairing_id"`
	DeviceID   string `json:"device_id"`
	DeviceName string `json:"device_name"`
	PublicKey  string `json:"public_key"`
	Timestamp  int64  `json:"timestamp"`
	Nonce      string `json:"nonce"`
	HMACProof  string `json:"hmac_proof"`
	Signature  string `json:"signature"`
}

type PairAck struct {
	PairingID   string `json:"pairing_id"`
	AgentID     string `json:"agent_id"`
	AgentName   string `json:"agent_name"`
	AgentPubKey string `json:"agent_pub_key"`
	Timestamp   int64  `json:"timestamp"`
	Signature   string `json:"signature"`
}

type Session struct {
	Payload QRPayload
	secret  []byte
	used    bool
}

type Manager struct {
	mu       sync.Mutex
	kp       *identity.KeyPair
	sessions map[string]*Session
}

func NewManager(kp *identity.KeyPair) *Manager {
	return &Manager{
		kp:       kp,
		sessions: make(map[string]*Session),
	}
}

func (m *Manager) CreateSession(agentName, signalingURL string, ttl time.Duration) (*QRPayload, string, error) {
	if ttl <= 0 {
		ttl = DefaultTTL
	}
	idBytes := make([]byte, 16)
	secretBytes := make([]byte, 32)
	if _, err := rand.Read(idBytes); err != nil {
		return nil, "", err
	}
	if _, err := rand.Read(secretBytes); err != nil {
		return nil, "", err
	}

	pairingID := base64.RawURLEncoding.EncodeToString(idBytes)
	secretB64 := base64.RawURLEncoding.EncodeToString(secretBytes)
	expires := time.Now().Add(ttl).Unix()

	payload := QRPayload{
		Version:       1,
		PairingID:     pairingID,
		PairingSecret: secretB64,
		AgentID:       m.kp.DeviceID,
		AgentName:     agentName,
		AgentPubKey:   m.kp.PublicKey,
		SignalingURL:  signalingURL,
		ExpiresAt:     expires,
	}

	m.mu.Lock()
	m.sessions[pairingID] = &Session{
		Payload: payload,
		secret:  secretBytes,
	}
	m.mu.Unlock()

	rawJSON, err := json.Marshal(payload)
	if err != nil {
		return nil, "", err
	}

	qr, err := qrcode.New(string(rawJSON), qrcode.Medium)
	if err != nil {
		return &payload, string(rawJSON), nil
	}
	return &payload, qr.ToSmallString(false), nil
}

// VerifyRequest validates a single-use pairing request and returns a signed PairAck.
func (m *Manager) VerifyRequest(req PairRequest, agentName string, now time.Time) (*PairAck, error) {
	m.mu.Lock()
	sess, ok := m.sessions[req.PairingID]
	if !ok {
		m.mu.Unlock()
		return nil, fmt.Errorf("unknown pairing_id")
	}
	if sess.used {
		m.mu.Unlock()
		return nil, fmt.Errorf("pairing session already used")
	}
	if now.Unix() > sess.Payload.ExpiresAt {
		delete(m.sessions, req.PairingID)
		m.mu.Unlock()
		return nil, fmt.Errorf("pairing session expired")
	}
	sess.used = true
	m.mu.Unlock()

	// Verify device_id matches public_key
	pubBytes, err := base64.StdEncoding.DecodeString(req.PublicKey)
	if err != nil || len(pubBytes) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("invalid client public key")
	}
	if identity.DeriveDeviceID(ed25519.PublicKey(pubBytes)) != req.DeviceID {
		return nil, fmt.Errorf("device_id mismatch")
	}

	// Verify HMAC-SHA256 proof using ephemeral pairing_secret
	mac := hmac.New(sha256.New, sess.secret)
	mac.Write([]byte(fmt.Sprintf("%s|%s|%d|%s", req.PairingID, req.DeviceID, req.Timestamp, req.Nonce)))
	expectedMAC := mac.Sum(nil)
	gotMAC, err := base64.StdEncoding.DecodeString(req.HMACProof)
	if err != nil || !hmac.Equal(expectedMAC, gotMAC) {
		return nil, fmt.Errorf("invalid pairing HMAC proof")
	}

	// Verify Ed25519 signature over canonical pairing string
	signMsg := []byte(fmt.Sprintf("pocketpc-pair-v1|%s|%s|%d|%s", req.PairingID, req.DeviceID, req.Timestamp, req.Nonce))
	if err := identity.VerifySignature(req.PublicKey, signMsg, req.Signature); err != nil {
		return nil, fmt.Errorf("invalid client signature: %w", err)
	}

	ts := now.Unix()
	ackMsg := []byte(fmt.Sprintf("pocketpc-pair-ack-v1|%s|%s|%d", req.PairingID, m.kp.DeviceID, ts))
	ack := &PairAck{
		PairingID:   req.PairingID,
		AgentID:     m.kp.DeviceID,
		AgentName:   agentName,
		AgentPubKey: m.kp.PublicKey,
		Timestamp:   ts,
		Signature:   m.kp.Sign(ackMsg),
	}
	return ack, nil
}
