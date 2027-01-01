package agent

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/pion/webrtc/v4"
	"github.com/pocketpc/windows-agent/internal/allowlist"
	"github.com/pocketpc/windows-agent/internal/apps"
	"github.com/pocketpc/windows-agent/internal/audio"
	"github.com/pocketpc/windows-agent/internal/audit"
	"github.com/pocketpc/windows-agent/internal/clipboard"
	"github.com/pocketpc/windows-agent/internal/files"
	"github.com/pocketpc/windows-agent/internal/identity"
	"github.com/pocketpc/windows-agent/internal/monitoring"
	"github.com/pocketpc/windows-agent/internal/pairing"
	"github.com/pocketpc/windows-agent/internal/rtc"
	"github.com/pocketpc/windows-agent/internal/signaling"
	"github.com/pocketpc/windows-agent/internal/terminal"
)

type Config struct {
	DataDir         string
	DeviceName      string
	SignalingURL    string
	RequireApproval bool // If true, prompt owner [y/N] on stdin even for paired devices
	TargetFPS       int
}

type SessionSDP struct {
	SessionID string `json:"session_id"`
	SDP       string `json:"sdp"`
	SDPType   string `json:"sdp_type"`
	Timestamp int64  `json:"timestamp"`
	Nonce     string `json:"nonce"`
	Signature string `json:"signature"`
}

type ICECandidatePayload struct {
	SessionID     string `json:"session_id"`
	Candidate     string `json:"candidate"`
	SDPMid        string `json:"sdp_mid"`
	SDPMLineIndex uint16 `json:"sdp_m_line_index"`
}

type Agent struct {
	cfg       Config
	kp        *identity.KeyPair
	allowlist *allowlist.Store
	pairing   *pairing.Manager
	audit     *audit.Logger
	filesSvc  *files.Service
	termMgr   *terminal.Manager
	appsSvc   *apps.Service
	monSvc    *monitoring.Service
	clipSvc   *clipboard.Service
	audioSvc  *audio.Service
	logger    *slog.Logger
	sigClient *signaling.Client

	mu         sync.RWMutex
	iceServers []signaling.ICEServer
	sessions   map[string]*rtc.Session
	seenNonces map[string]time.Time
	rootCtx    context.Context
}

func New(cfg Config, logger *slog.Logger) (*Agent, error) {
	if logger == nil {
		logger = slog.Default()
	}
	if cfg.DeviceName == "" {
		host, _ := os.Hostname()
		if host == "" {
			host = "Windows-PC"
		}
		cfg.DeviceName = host
	}
	if cfg.TargetFPS <= 0 {
		cfg.TargetFPS = 30
	}

	kp, err := identity.LoadOrCreate(filepath.Join(cfg.DataDir, "identity.json"))
	if err != nil {
		return nil, fmt.Errorf("identity: %w", err)
	}
	al, err := allowlist.Open(filepath.Join(cfg.DataDir, "allowlist.json"))
	if err != nil {
		return nil, fmt.Errorf("allowlist: %w", err)
	}
	aud, err := audit.NewLogger(filepath.Join(cfg.DataDir, "audit.log"))
	if err != nil {
		return nil, fmt.Errorf("audit: %w", err)
	}

	a := &Agent{
		cfg:        cfg,
		kp:         kp,
		allowlist:  al,
		pairing:    pairing.NewManager(kp),
		audit:      aud,
		filesSvc:   files.NewService(files.DefaultPolicy(), aud),
		termMgr:    terminal.NewManager(terminal.DefaultPolicy(), aud),
		appsSvc:    apps.NewService(aud),
		monSvc:     monitoring.NewService(aud),
		clipSvc:    clipboard.NewService(false, aud),
		audioSvc:   audio.NewService(logger, aud),
		logger:     logger,
		sessions:   make(map[string]*rtc.Session),
		seenNonces: make(map[string]time.Time),
		rootCtx:    context.Background(),
	}

	a.sigClient = signaling.NewClient(
		cfg.SignalingURL,
		cfg.DeviceName,
		kp,
		logger,
		a.handleSignalingMessage,
		func(servers []signaling.ICEServer) {
			a.mu.Lock()
			a.iceServers = servers
			a.mu.Unlock()
		},
	)

	return a, nil
}

func (a *Agent) DeviceID() string            { return a.kp.DeviceID }
func (a *Agent) DeviceName() string          { return a.cfg.DeviceName }
func (a *Agent) Allowlist() *allowlist.Store { return a.allowlist }

func (a *Agent) CreatePairingQR(ttl time.Duration) (*pairing.QRPayload, string, error) {
	payload, qrStr, err := a.pairing.CreateSession(a.cfg.DeviceName, a.cfg.SignalingURL, ttl)
	if err == nil {
		a.audit.Log("pairing", "session_created", "", "ok", "pairing_id="+payload.PairingID)
	}
	return payload, qrStr, err
}

func (a *Agent) Run(ctx context.Context) {
	a.mu.Lock()
	a.rootCtx = ctx
	a.mu.Unlock()
	a.audit.Log("agent", "start", a.kp.DeviceID, "ok", "signaling="+a.cfg.SignalingURL)
	a.sigClient.Run(ctx)
}

func (a *Agent) TerminateAllSessions(reason string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.termMgr != nil {
		a.termMgr.CloseAll()
	}
	for id, s := range a.sessions {
		s.Close()
		delete(a.sessions, id)
		a.audit.Log("session", "terminated", s.PeerID, "ok", reason)
	}
}

func (a *Agent) handleSignalingMessage(env signaling.Envelope) {
	switch env.Type {
	case "pair_request":
		a.handlePairRequest(env)
	case "session_offer":
		a.handleSessionOffer(env)
	case "ice_candidate":
		a.handleICECandidate(env)
	case "session_terminate":
		a.handleSessionTerminate(env)
	default:
		a.logger.Debug("unhandled signaling message", "type", env.Type, "from", env.From)
	}
}

func (a *Agent) handlePairRequest(env signaling.Envelope) {
	var req pairing.PairRequest
	if err := json.Unmarshal(env.Payload, &req); err != nil {
		a.sendPairReject(env.From, env.ID, "malformed pair_request")
		return
	}
	if env.From != "" && env.From != req.DeviceID {
		a.audit.Log("pairing", "pair_request", env.From, "denied", "sender mismatch")
		a.sendPairReject(env.From, env.ID, "sender mismatch")
		return
	}

	ack, err := a.pairing.VerifyRequest(req, a.cfg.DeviceName, time.Now())
	if err != nil {
		a.audit.Log("pairing", "pair_request", req.DeviceID, "denied", err.Error())
		a.sendPairReject(env.From, env.ID, err.Error())
		return
	}

	devName := req.DeviceName
	if devName == "" {
		devName = "Android Device"
	}
	if err := a.allowlist.AddOrUpdate(allowlist.Device{
		DeviceID:   req.DeviceID,
		DeviceName: devName,
		PublicKey:  req.PublicKey,
		PairedAt:   time.Now().UTC(),
		LastSeen:   time.Now().UTC(),
	}); err != nil {
		a.sendPairReject(env.From, env.ID, "failed to persist allowlist")
		return
	}

	a.audit.Log("pairing", "pair_complete", req.DeviceID, "ok", "device_name="+devName)
	ackBytes, _ := json.Marshal(ack)
	_ = a.sigClient.Send(signaling.Envelope{
		Type:      "pair_ack",
		ID:        env.ID,
		To:        req.DeviceID,
		Timestamp: time.Now().Unix(),
		Payload:   ackBytes,
	})
}

func (a *Agent) handleSessionOffer(env signaling.Envelope) {
	dev, ok := a.allowlist.IsAuthorized(env.From)
	if !ok {
		a.audit.Log("session", "offer_received", env.From, "denied", "device not in allowlist or revoked")
		a.sendSessionReject(env.From, env.ID, "", "unauthorized_device")
		return
	}

	var offer SessionSDP
	if err := json.Unmarshal(env.Payload, &offer); err != nil {
		a.sendSessionReject(env.From, env.ID, "", "malformed_offer")
		return
	}

	if err := a.verifySessionSDP(dev.PublicKey, offer); err != nil {
		a.audit.Log("session", "offer_signature", dev.DeviceID, "denied", err.Error())
		a.sendSessionReject(env.From, env.ID, offer.SessionID, err.Error())
		return
	}

	if !a.requestOwnerConsent(dev) {
		a.audit.Log("session", "offer_consent", dev.DeviceID, "denied", "owner rejected")
		a.sendSessionReject(env.From, env.ID, offer.SessionID, "rejected_by_owner")
		return
	}

	a.mu.RLock()
	iceSrvs := append([]signaling.ICEServer(nil), a.iceServers...)
	ctx := a.rootCtx
	a.mu.RUnlock()

	sess, err := rtc.NewSession(
		offer.SessionID,
		dev.DeviceID,
		iceSrvs,
		a.filesSvc,
		a.termMgr,
		a.appsSvc,
		a.monSvc,
		a.clipSvc,
		a.logger,
		func(cand webrtc.ICECandidateInit) {
			mid := ""
			if cand.SDPMid != nil {
				mid = *cand.SDPMid
			}
			var idx uint16
			if cand.SDPMLineIndex != nil {
				idx = *cand.SDPMLineIndex
			}
			raw, _ := json.Marshal(ICECandidatePayload{
				SessionID:     offer.SessionID,
				Candidate:     cand.Candidate,
				SDPMid:        mid,
				SDPMLineIndex: idx,
			})
			_ = a.sigClient.Send(signaling.Envelope{
				Type:      "ice_candidate",
				To:        dev.DeviceID,
				Timestamp: time.Now().Unix(),
				Payload:   raw,
			})
		},
		func(reason string) {
			a.mu.Lock()
			delete(a.sessions, offer.SessionID)
			a.mu.Unlock()
			a.audit.Log("session", "ended", dev.DeviceID, "ok", reason)
		},
	)
	if err != nil {
		a.sendSessionReject(env.From, env.ID, offer.SessionID, "webrtc_init_failed")
		return
	}
	sess.SetAudioService(a.audioSvc)

	answerSDP, err := sess.AcceptOffer(offer.SDP)
	if err != nil {
		sess.Close()
		a.sendSessionReject(env.From, env.ID, offer.SessionID, "sdp_answer_failed")
		return
	}

	a.mu.Lock()
	var oldSessions []*rtc.Session
	for id, old := range a.sessions {
		if old.PeerID == dev.DeviceID {
			oldSessions = append(oldSessions, old)
			delete(a.sessions, id)
		}
	}
	a.sessions[offer.SessionID] = sess
	a.mu.Unlock()
	for _, old := range oldSessions {
		old.Close()
	}

	ansPayload := a.signSessionSDP(offer.SessionID, answerSDP, "answer")
	ansBytes, _ := json.Marshal(ansPayload)
	_ = a.sigClient.Send(signaling.Envelope{
		Type:      "session_answer",
		ID:        env.ID,
		To:        dev.DeviceID,
		Timestamp: time.Now().Unix(),
		Payload:   ansBytes,
	})

	if err := sess.StartStreaming(ctx, a.cfg.TargetFPS); err != nil {
		a.logger.Error("failed to start desktop stream", "err", err)
	}
	a.audit.Log("session", "started", dev.DeviceID, "ok", "session_id="+offer.SessionID)
}

func (a *Agent) handleICECandidate(env signaling.Envelope) {
	if _, ok := a.allowlist.IsAuthorized(env.From); !ok {
		return
	}
	var p ICECandidatePayload
	if err := json.Unmarshal(env.Payload, &p); err != nil {
		return
	}
	a.mu.RLock()
	sess := a.sessions[p.SessionID]
	a.mu.RUnlock()
	if sess == nil || sess.PeerID != env.From {
		return
	}
	mid := p.SDPMid
	idx := p.SDPMLineIndex
	_ = sess.AddICECandidate(webrtc.ICECandidateInit{
		Candidate:     p.Candidate,
		SDPMid:        &mid,
		SDPMLineIndex: &idx,
	})
}

func (a *Agent) handleSessionTerminate(env signaling.Envelope) {
	var p struct {
		SessionID string `json:"session_id"`
		Reason    string `json:"reason"`
	}
	_ = json.Unmarshal(env.Payload, &p)

	a.mu.Lock()
	if p.SessionID != "" {
		if s, ok := a.sessions[p.SessionID]; ok && s.PeerID == env.From {
			s.Close()
			delete(a.sessions, p.SessionID)
		}
	}
	a.mu.Unlock()
	a.audit.Log("session", "client_terminated", env.From, "ok", p.Reason)
}

func (a *Agent) verifySessionSDP(pubKeyB64 string, s SessionSDP) error {
	now := time.Now()
	diff := now.Unix() - s.Timestamp
	if diff < -30 || diff > 30 {
		return fmt.Errorf("session offer timestamp expired")
	}
	a.mu.Lock()
	for k, exp := range a.seenNonces {
		if now.After(exp) {
			delete(a.seenNonces, k)
		}
	}
	nonceKey := s.SessionID + ":" + s.Nonce
	if _, exists := a.seenNonces[nonceKey]; exists || s.Nonce == "" {
		a.mu.Unlock()
		return fmt.Errorf("replayed or empty session nonce")
	}
	a.seenNonces[nonceKey] = now.Add(60 * time.Second)
	a.mu.Unlock()

	sdpHash := sha256.Sum256([]byte(s.SDP))
	canonical := fmt.Sprintf("pocketpc-session-v1|%s|%s|%d|%s|%s",
		s.SessionID, s.SDPType, s.Timestamp, s.Nonce, hex.EncodeToString(sdpHash[:]))
	return identity.VerifySignature(pubKeyB64, []byte(canonical), s.Signature)
}

func (a *Agent) signSessionSDP(sessionID, sdp, sdpType string) SessionSDP {
	nonceBytes := make([]byte, 16)
	_, _ = rand.Read(nonceBytes)
	nonce := base64.RawURLEncoding.EncodeToString(nonceBytes)
	ts := time.Now().Unix()
	sdpHash := sha256.Sum256([]byte(sdp))
	canonical := fmt.Sprintf("pocketpc-session-v1|%s|%s|%d|%s|%s",
		sessionID, sdpType, ts, nonce, hex.EncodeToString(sdpHash[:]))
	return SessionSDP{
		SessionID: sessionID,
		SDP:       sdp,
		SDPType:   sdpType,
		Timestamp: ts,
		Nonce:     nonce,
		Signature: a.kp.Sign([]byte(canonical)),
	}
}

func (a *Agent) requestOwnerConsent(dev *allowlist.Device) bool {
	if !a.cfg.RequireApproval {
		a.logger.Info("auto-approved paired device session", "device_name", dev.DeviceName, "device_id", dev.DeviceID)
		return true
	}
	fmt.Printf("\n[PocketPC] Incoming remote desktop request from %s (%s). Allow? [y/N]: ", dev.DeviceName, dev.DeviceID)
	reader := bufio.NewReader(os.Stdin)
	line, err := reader.ReadString('\n')
	if err != nil {
		return false
	}
	ans := strings.TrimSpace(strings.ToLower(line))
	return ans == "y" || ans == "yes"
}

func (a *Agent) sendPairReject(to, id, reason string) {
	if to == "" {
		return
	}
	raw, _ := json.Marshal(map[string]string{"reason": reason})
	_ = a.sigClient.Send(signaling.Envelope{
		Type:      "pair_reject",
		ID:        id,
		To:        to,
		Timestamp: time.Now().Unix(),
		Payload:   raw,
	})
}

func (a *Agent) sendSessionReject(to, id, sessionID, reason string) {
	if to == "" {
		return
	}
	raw, _ := json.Marshal(map[string]string{
		"session_id": sessionID,
		"reason":     reason,
	})
	_ = a.sigClient.Send(signaling.Envelope{
		Type:      "session_reject",
		ID:        id,
		To:        to,
		Timestamp: time.Now().Unix(),
		Payload:   raw,
	})
}
