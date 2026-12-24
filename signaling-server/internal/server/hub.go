package server

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/pocketpc/signaling-server/internal/protocol"
	"github.com/pocketpc/signaling-server/internal/security"
	"github.com/pocketpc/signaling-server/internal/turn"
)

const (
	maxMessageBytes  = 64 * 1024
	authTimeout      = 10 * time.Second
	timestampSkewSec = 30
)

type Peer struct {
	DeviceID   string
	DeviceType string
	Conn       *websocket.Conn
	mu         sync.Mutex
}

func (p *Peer) SendJSON(v any) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.Conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	return p.Conn.WriteJSON(v)
}

type Hub struct {
	logger       *slog.Logger
	turnCfg      turn.Config
	replayCache  *security.ReplayCache
	connLimiter  *security.RateLimiter
	msgLimiter   *security.RateLimiter
	upgrader     websocket.Upgrader
	mu           sync.RWMutex
	peers        map[string]*Peer
}

func NewHub(logger *slog.Logger, turnCfg turn.Config) *Hub {
	if logger == nil {
		logger = slog.Default()
	}
	return &Hub{
		logger:      logger,
		turnCfg:     turnCfg,
		replayCache: security.NewReplayCache(90*time.Second, 20000),
		connLimiter: security.NewRateLimiter(5, 15),
		msgLimiter:  security.NewRateLimiter(30, 60),
		upgrader: websocket.Upgrader{
			ReadBufferSize:  4096,
			WriteBufferSize: 4096,
			CheckOrigin: func(r *http.Request) bool {
				return true // Native clients + WebSocket auth enforces cryptographic identity.
			},
		},
		peers: make(map[string]*Peer),
	}
}

func (h *Hub) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})
	mux.HandleFunc("/ws", h.handleWS)
	return mux
}

func (h *Hub) handleWS(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	if !h.connLimiter.Allow(ip, time.Now()) {
		http.Error(w, "rate limit exceeded", http.StatusTooManyRequests)
		return
	}

	conn, err := h.upgrader.Upgrade(w, r, nil)
	if err != nil {
		h.logger.Warn("websocket upgrade failed", "ip", ip, "err", err)
		return
	}
	defer conn.Close()
	conn.SetReadLimit(maxMessageBytes)

	peer, err := h.authenticate(conn, ip)
	if err != nil {
		h.logger.Warn("authentication failed", "ip", ip, "err", err)
		_ = sendError(conn, "auth_failed", err.Error())
		return
	}

	h.registerPeer(peer)
	defer h.unregisterPeer(peer)

	h.logger.Info("peer authenticated", "device_id", peer.DeviceID, "type", peer.DeviceType, "ip", ip)

	// Send AuthOK with ephemeral ICE servers.
	authOKPayload, _ := json.Marshal(protocol.AuthOKPayload{
		DeviceID:   peer.DeviceID,
		ICEServers: turn.BuildICEServers(h.turnCfg, peer.DeviceID, time.Now()),
		ServerTime: time.Now().Unix(),
	})
	if err := peer.SendJSON(protocol.Envelope{
		Type:      protocol.TypeAuthOK,
		Timestamp: time.Now().Unix(),
		Payload:   authOKPayload,
	}); err != nil {
		return
	}

	h.readLoop(peer)
}

func (h *Hub) authenticate(conn *websocket.Conn, ip string) (*Peer, error) {
	challengeBytes := make([]byte, 32)
	if _, err := rand.Read(challengeBytes); err != nil {
		return nil, err
	}
	challenge := base64.RawURLEncoding.EncodeToString(challengeBytes)

	challengePayload, _ := json.Marshal(protocol.AuthChallengePayload{
		Challenge: challenge,
		Timestamp: time.Now().Unix(),
	})
	conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	if err := conn.WriteJSON(protocol.Envelope{
		Type:      protocol.TypeAuthChallenge,
		Timestamp: time.Now().Unix(),
		Payload:   challengePayload,
	}); err != nil {
		return nil, err
	}

	conn.SetReadDeadline(time.Now().Add(authTimeout))
	var env protocol.Envelope
	if err := conn.ReadJSON(&env); err != nil {
		return nil, err
	}
	conn.SetReadDeadline(time.Time{})

	if env.Type != protocol.TypeAuthResponse {
		return nil, errMsg("expected auth_response")
	}

	var resp protocol.AuthResponsePayload
	if err := json.Unmarshal(env.Payload, &resp); err != nil {
		return nil, errMsg("malformed auth_response payload")
	}

	now := time.Now()
	diff := now.Unix() - resp.Timestamp
	if diff < -timestampSkewSec || diff > timestampSkewSec {
		return nil, errMsg("timestamp outside allowed skew")
	}

	if !h.replayCache.CheckAndStore("auth:"+resp.DeviceID+":"+resp.Nonce, now) {
		return nil, errMsg("replayed auth nonce")
	}

	if err := protocol.VerifyAuthResponse(resp, challenge); err != nil {
		return nil, err
	}

	return &Peer{
		DeviceID:   resp.DeviceID,
		DeviceType: resp.DeviceType,
		Conn:       conn,
	}, nil
}

func (h *Hub) readLoop(peer *Peer) {
	for {
		var env protocol.Envelope
		if err := peer.Conn.ReadJSON(&env); err != nil {
			return
		}
		if !h.msgLimiter.Allow(peer.DeviceID, time.Now()) {
			_ = peer.SendJSON(protocol.Envelope{
				Type:    protocol.TypeError,
				Payload: mustJSON(protocol.ErrorPayload{Code: "rate_limited", Message: "too many messages"}),
			})
			continue
		}

		switch env.Type {
		case protocol.TypePing:
			_ = peer.SendJSON(protocol.Envelope{
				Type:      protocol.TypePong,
				ID:        env.ID,
				Timestamp: time.Now().Unix(),
			})
		case protocol.TypePeerStatus:
			// Query if target device is online.
			target := h.getPeer(env.To)
			_ = peer.SendJSON(protocol.Envelope{
				Type:      protocol.TypePeerStatus,
				ID:        env.ID,
				Timestamp: time.Now().Unix(),
				Payload: mustJSON(protocol.PeerStatusPayload{
					DeviceID: env.To,
					Online:   target != nil,
				}),
			})
		case protocol.TypePairRequest,
			protocol.TypePairAck,
			protocol.TypePairReject,
			protocol.TypeSessionOffer,
			protocol.TypeSessionAnswer,
			protocol.TypeSessionReject,
			protocol.TypeICECandidate,
			protocol.TypeSessionTerminate:
			if env.To == "" {
				_ = peer.SendJSON(protocol.Envelope{
					Type:    protocol.TypeError,
					ID:      env.ID,
					Payload: mustJSON(protocol.ErrorPayload{Code: "missing_target", Message: "to field is required"}),
				})
				continue
			}
			// Enforce authenticated sender identity; never trust client-supplied From.
			env.From = peer.DeviceID
			target := h.getPeer(env.To)
			if target == nil {
				_ = peer.SendJSON(protocol.Envelope{
					Type:    protocol.TypeError,
					ID:      env.ID,
					Payload: mustJSON(protocol.ErrorPayload{Code: "peer_offline", Message: "target device is offline"}),
				})
				continue
			}
			if err := target.SendJSON(env); err != nil {
				h.logger.Warn("relay failed", "from", peer.DeviceID, "to", env.To, "err", err)
			}
		default:
			_ = peer.SendJSON(protocol.Envelope{
				Type:    protocol.TypeError,
				ID:      env.ID,
				Payload: mustJSON(protocol.ErrorPayload{Code: "unknown_type", Message: "unsupported message type"}),
			})
		}
	}
}

func (h *Hub) registerPeer(p *Peer) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if old, ok := h.peers[p.DeviceID]; ok && old != p {
		_ = old.Conn.Close()
	}
	h.peers[p.DeviceID] = p
}

func (h *Hub) unregisterPeer(p *Peer) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if cur, ok := h.peers[p.DeviceID]; ok && cur == p {
		delete(h.peers, p.DeviceID)
	}
}

func (h *Hub) getPeer(deviceID string) *Peer {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.peers[deviceID]
}

func sendError(conn *websocket.Conn, code, msg string) error {
	return conn.WriteJSON(protocol.Envelope{
		Type:    protocol.TypeAuthError,
		Payload: mustJSON(protocol.ErrorPayload{Code: code, Message: msg}),
	})
}

func mustJSON(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		return xff
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

type errMsg string

func (e errMsg) Error() string { return string(e) }
