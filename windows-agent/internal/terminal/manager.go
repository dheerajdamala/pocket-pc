package terminal

import (
	"encoding/json"
	"fmt"
	"sync"

	"github.com/pocketpc/windows-agent/internal/audit"
)

type Request struct {
	ReqID     string          `json:"req_id"`
	SessionID string          `json:"session_id"`
	Op        string          `json:"op"`
	Params    json.RawMessage `json:"params,omitempty"`
}

type Response struct {
	ReqID     string `json:"req_id"`
	Op        string `json:"op"`
	OK        bool   `json:"ok"`
	ErrorCode string `json:"error_code,omitempty"`
	Error     string `json:"error,omitempty"`
	Data      any    `json:"data,omitempty"`
}

type Manager struct {
	mu       sync.Mutex
	policy   Policy
	audit    *AuditHelper
	limiter  *RateLimiter
	sessions map[string]*Session
}

func NewManager(policy Policy, aud *audit.Logger) *Manager {
	return &Manager{
		policy:   policy,
		audit:    NewAuditHelper(aud),
		limiter:  NewRateLimiter(policy.MaxCommandsPerSecond, policy.BurstCommands),
		sessions: make(map[string]*Session),
	}
}

func (m *Manager) HandleMessage(peerID, expectedSessionID string, raw []byte, onOutput func(OutputEvent)) []byte {
	var req Request
	if err := json.Unmarshal(raw, &req); err != nil {
		return mustJSON(Response{OK: false, ErrorCode: "bad_request", Error: "malformed JSON"})
	}
	if req.SessionID != expectedSessionID {
		m.audit.Log("auth", peerID, "denied", "session_id mismatch")
		return mustJSON(Response{ReqID: req.ReqID, Op: req.Op, OK: false, ErrorCode: "unauthorized", Error: "invalid session_id"})
	}
	if !m.limiter.Allow() {
		return mustJSON(Response{ReqID: req.ReqID, Op: req.Op, OK: false, ErrorCode: "rate_limited", Error: "too many terminal requests"})
	}

	data, code, err := m.dispatch(peerID, expectedSessionID, req, onOutput)
	if err != nil {
		return mustJSON(Response{
			ReqID:     req.ReqID,
			Op:        req.Op,
			OK:        false,
			ErrorCode: code,
			Error:     err.Error(),
		})
	}
	return mustJSON(Response{
		ReqID: req.ReqID,
		Op:    req.Op,
		OK:    true,
		Data:  data,
	})
}

func (m *Manager) dispatch(peerID, sessionID string, req Request, onOutput func(OutputEvent)) (any, string, error) {
	switch req.Op {
	case "terminal_create":
		var p struct {
			Shell string `json:"shell"`
			CWD   string `json:"cwd"`
			Cols  int    `json:"cols"`
			Rows  int    `json:"rows"`
		}
		if len(req.Params) > 0 {
			if err := json.Unmarshal(req.Params, &p); err != nil {
				return nil, "bad_params", err
			}
		}

		m.mu.Lock()
		activeCount := 0
		for _, s := range m.sessions {
			if s.SessionID == sessionID && s.Info().Status == "running" {
				activeCount++
			}
		}
		if activeCount >= m.policy.MaxConcurrentSessions {
			m.mu.Unlock()
			return nil, "limit_exceeded", fmt.Errorf("max concurrent terminal sessions (%d) reached", m.policy.MaxConcurrentSessions)
		}
		m.mu.Unlock()

		sess, err := StartSession(sessionID, peerID, p.Shell, p.CWD, p.Cols, p.Rows, m.policy, onOutput)
		if err != nil {
			m.audit.Log("create", peerID, "error", err.Error())
			return nil, "create_failed", err
		}

		m.mu.Lock()
		m.sessions[sess.ID] = sess
		m.mu.Unlock()

		info := sess.Info()
		m.audit.Log("create", peerID, "ok", fmt.Sprintf("term_id=%s shell=%s cwd=%s", info.TermID, info.Shell, info.CWD))
		return info, "", nil

	case "terminal_input":
		var p struct {
			TermID string `json:"term_id"`
			Data   string `json:"data"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, "bad_params", err
		}
		sess, err := m.getOwnedSession(sessionID, p.TermID)
		if err != nil {
			return nil, "not_found", err
		}
		m.audit.LogCommand(peerID, sess.ID, sess.Shell, p.Data)
		if err := sess.WriteInput(p.Data); err != nil {
			return nil, "write_failed", err
		}
		return map[string]bool{"sent": true}, "", nil

	case "terminal_resize":
		var p struct {
			TermID string `json:"term_id"`
			Cols   int    `json:"cols"`
			Rows   int    `json:"rows"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, "bad_params", err
		}
		sess, err := m.getOwnedSession(sessionID, p.TermID)
		if err != nil {
			return nil, "not_found", err
		}
		sess.Resize(p.Cols, p.Rows)
		return sess.Info(), "", nil

	case "terminal_interrupt":
		var p struct {
			TermID string `json:"term_id"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, "bad_params", err
		}
		sess, err := m.getOwnedSession(sessionID, p.TermID)
		if err != nil {
			return nil, "not_found", err
		}
		m.audit.Log("interrupt", peerID, "ok", "term_id="+sess.ID)
		if err := sess.Interrupt(); err != nil {
			return nil, "interrupt_failed", err
		}
		return sess.Info(), "", nil

	case "terminal_close":
		var p struct {
			TermID string `json:"term_id"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, "bad_params", err
		}
		sess, err := m.getOwnedSession(sessionID, p.TermID)
		if err != nil {
			return nil, "not_found", err
		}
		sess.Close()
		m.mu.Lock()
		delete(m.sessions, sess.ID)
		m.mu.Unlock()
		m.audit.Log("close", peerID, "ok", "term_id="+sess.ID)
		return map[string]bool{"closed": true}, "", nil

	case "terminal_status":
		var p struct {
			TermID string `json:"term_id"`
		}
		if len(req.Params) > 0 {
			_ = json.Unmarshal(req.Params, &p)
		}
		if p.TermID != "" {
			sess, err := m.getOwnedSession(sessionID, p.TermID)
			if err != nil {
				return nil, "not_found", err
			}
			return sess.Info(), "", nil
		}
		m.mu.Lock()
		var list []SessionInfo
		for _, s := range m.sessions {
			if s.SessionID == sessionID {
				list = append(list, s.Info())
			}
		}
		m.mu.Unlock()
		return map[string]any{"sessions": list}, "", nil

	default:
		return nil, "unknown_op", fmt.Errorf("unsupported terminal operation: %s", req.Op)
	}
}

func (m *Manager) getOwnedSession(sessionID, termID string) (*Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	sess, ok := m.sessions[termID]
	if !ok || sess.SessionID != sessionID {
		return nil, fmt.Errorf("terminal session not found or unauthorized: %s", termID)
	}
	return sess, nil
}

func (m *Manager) CloseBySession(sessionID string) {
	m.mu.Lock()
	var toClose []*Session
	for id, s := range m.sessions {
		if s.SessionID == sessionID {
			toClose = append(toClose, s)
			delete(m.sessions, id)
		}
	}
	m.mu.Unlock()
	for _, s := range toClose {
		s.Close()
	}
}

func (m *Manager) CloseAll() {
	m.mu.Lock()
	var toClose []*Session
	for id, s := range m.sessions {
		toClose = append(toClose, s)
		delete(m.sessions, id)
	}
	m.mu.Unlock()
	for _, s := range toClose {
		s.Close()
	}
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}
