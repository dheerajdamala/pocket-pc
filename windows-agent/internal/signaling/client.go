package signaling

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/pocketpc/windows-agent/internal/identity"
)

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
	DeviceType string `json:"device_type"`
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

type Client struct {
	url        string
	deviceName string
	kp         *identity.KeyPair
	logger     *slog.Logger
	onMessage  func(Envelope)
	onICESrv   func([]ICEServer)

	mu   sync.Mutex
	conn *websocket.Conn
}

func NewClient(url, deviceName string, kp *identity.KeyPair, logger *slog.Logger, onMessage func(Envelope), onICESrv func([]ICEServer)) *Client {
	if logger == nil {
		logger = slog.Default()
	}
	return &Client{
		url:        url,
		deviceName: deviceName,
		kp:         kp,
		logger:     logger,
		onMessage:  onMessage,
		onICESrv:   onICESrv,
	}
}

// Run maintains a persistent authenticated signaling connection with exponential backoff.
func (c *Client) Run(ctx context.Context) {
	backoff := time.Second
	for {
		if ctx.Err() != nil {
			return
		}
		err := c.connectOnce(ctx)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			c.logger.Warn("signaling disconnected", "err", err, "retry_in", backoff)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		backoff *= 2
		if backoff > 30*time.Second {
			backoff = 30 * time.Second
		}
	}
}

func (c *Client) connectOnce(ctx context.Context) error {
	conn, _, err := websocket.DefaultDialer.DialContext(ctx, c.url, nil)
	if err != nil {
		return fmt.Errorf("dial: %w", err)
	}
	defer func() {
		c.mu.Lock()
		if c.conn == conn {
			c.conn = nil
		}
		c.mu.Unlock()
		_ = conn.Close()
	}()

	// 1. Read auth_challenge
	var chEnv Envelope
	if err := conn.ReadJSON(&chEnv); err != nil {
		return fmt.Errorf("read challenge: %w", err)
	}
	if chEnv.Type != "auth_challenge" {
		return fmt.Errorf("expected auth_challenge, got %s", chEnv.Type)
	}
	var ch AuthChallengePayload
	if err := json.Unmarshal(chEnv.Payload, &ch); err != nil {
		return fmt.Errorf("parse challenge: %w", err)
	}

	// 2. Sign and send auth_response
	nonceBytes := make([]byte, 16)
	_, _ = rand.Read(nonceBytes)
	nonce := base64.RawURLEncoding.EncodeToString(nonceBytes)
	ts := time.Now().Unix()

	signStr := fmt.Sprintf("pocketpc-auth-v1|%s|%s|%d|%s", ch.Challenge, c.kp.DeviceID, ts, nonce)
	sig := c.kp.Sign([]byte(signStr))

	respPayload, _ := json.Marshal(AuthResponsePayload{
		DeviceID:   c.kp.DeviceID,
		PublicKey:  c.kp.PublicKey,
		DeviceType: "agent",
		DeviceName: c.deviceName,
		Challenge:  ch.Challenge,
		Timestamp:  ts,
		Nonce:      nonce,
		Signature:  sig,
	})
	if err := conn.WriteJSON(Envelope{
		Type:    "auth_response",
		Payload: respPayload,
	}); err != nil {
		return fmt.Errorf("write auth_response: %w", err)
	}

	// 3. Read auth_ok
	var okEnv Envelope
	if err := conn.ReadJSON(&okEnv); err != nil {
		return fmt.Errorf("read auth_ok: %w", err)
	}
	if okEnv.Type != "auth_ok" {
		return fmt.Errorf("auth failed (%s): %s", okEnv.Type, string(okEnv.Payload))
	}
	var okPayload AuthOKPayload
	if err := json.Unmarshal(okEnv.Payload, &okPayload); err == nil && c.onICESrv != nil {
		c.onICESrv(okPayload.ICEServers)
	}

	c.mu.Lock()
	c.conn = conn
	c.mu.Unlock()
	c.logger.Info("signaling connected and authenticated", "device_id", c.kp.DeviceID)

	// Heartbeat goroutine
	pingDone := make(chan struct{})
	go func() {
		ticker := time.NewTicker(25 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-pingDone:
				return
			case <-ctx.Done():
				_ = conn.Close()
				return
			case <-ticker.C:
				_ = c.Send(Envelope{Type: "ping", Timestamp: time.Now().Unix()})
			}
		}
	}()
	defer close(pingDone)

	for {
		var env Envelope
		if err := conn.ReadJSON(&env); err != nil {
			return err
		}
		if env.Type == "pong" {
			continue
		}
		if c.onMessage != nil {
			c.onMessage(env)
		}
	}
}

func (c *Client) Send(env Envelope) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn == nil {
		return fmt.Errorf("signaling not connected")
	}
	c.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	return c.conn.WriteJSON(env)
}
