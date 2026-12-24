package terminal

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"os/exec"
	"sync"
	"sync/atomic"
	"time"
)

type OutputEvent struct {
	Type      string `json:"type"`
	TermID    string `json:"term_id"`
	Stream    string `json:"stream"` // stdout, stderr, system
	Data      string `json:"data"`
	Seq       uint64 `json:"seq"`
	Timestamp int64  `json:"timestamp"`
}

type SessionInfo struct {
	TermID     string `json:"term_id"`
	Shell      string `json:"shell"`
	CWD        string `json:"cwd"`
	Cols       int    `json:"cols"`
	Rows       int    `json:"rows"`
	PID        int    `json:"pid"`
	Status     string `json:"status"` // running, exited, closed
	ExitCode   int    `json:"exit_code"`
	CreatedAt  int64  `json:"created_at"`
	LastActive int64  `json:"last_active"`
}

type Session struct {
	ID         string
	Shell      string
	PeerID     string
	SessionID  string
	CWD        string
	Cols       int
	Rows       int
	CreatedAt  time.Time
	lastActive atomic.Int64
	seq        atomic.Uint64
	closed     atomic.Bool

	mu       sync.Mutex
	cmd      *exec.Cmd
	stdin    io.WriteCloser
	status   string
	exitCode int
	onOutput func(OutputEvent)
	policy   Policy
}

func StartSession(sessionID, peerID, shell, cwd string, cols, rows int, policy Policy, onOutput func(OutputEvent)) (*Session, error) {
	sh, err := ValidateShell(shell)
	if err != nil {
		return nil, err
	}
	validCWD, err := ValidateCWD(cwd)
	if err != nil {
		return nil, err
	}
	if cols <= 0 {
		cols = 120
	}
	if rows <= 0 {
		rows = 30
	}

	b := make([]byte, 8)
	_, _ = rand.Read(b)
	termID := "term-" + hex.EncodeToString(b)

	s := &Session{
		ID:        termID,
		Shell:     sh,
		PeerID:    peerID,
		SessionID: sessionID,
		CWD:       validCWD,
		Cols:      cols,
		Rows:      rows,
		CreatedAt: time.Now(),
		status:    "running",
		onOutput:  onOutput,
		policy:    policy,
	}
	s.lastActive.Store(time.Now().Unix())

	if err := s.spawn(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Session) spawn() error {
	var cmd *exec.Cmd
	if s.Shell == "cmd" {
		cmd = buildCMDCmd(s.CWD)
	} else {
		cmd = buildPowerShellCmd(s.CWD)
	}

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return fmt.Errorf("stdin pipe: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("stdout pipe: %w", err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return fmt.Errorf("stderr pipe: %w", err)
	}

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start %s: %w", s.Shell, err)
	}

	s.mu.Lock()
	s.cmd = cmd
	s.stdin = stdin
	s.status = "running"
	s.mu.Unlock()

	go pipeOutput(stdout, s.policy.MaxOutputChunkBytes, &s.closed, func(data string) {
		s.emit("stdout", data)
	})
	go pipeOutput(stderr, s.policy.MaxOutputChunkBytes, &s.closed, func(data string) {
		s.emit("stderr", data)
	})
	go s.waitLoop(cmd)

	return nil
}

func (s *Session) waitLoop(cmd *exec.Cmd) {
	err := cmd.Wait()
	code := 0
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			code = exitErr.ExitCode()
		} else {
			code = -1
		}
	}

	s.mu.Lock()
	isCurrent := s.cmd == cmd
	if isCurrent && !s.closed.Load() {
		s.status = "exited"
		s.exitCode = code
	}
	s.mu.Unlock()

	if isCurrent && !s.closed.Load() {
		s.emit("system", fmt.Sprintf("\n[process exited with code %d]\n", code))
	}
}

func (s *Session) WriteInput(data string) error {
	if s.closed.Load() {
		return fmt.Errorf("terminal session closed")
	}
	if len(data) > s.policy.MaxInputBytes {
		return fmt.Errorf("input exceeds max size %d", s.policy.MaxInputBytes)
	}
	s.lastActive.Store(time.Now().Unix())

	s.mu.Lock()
	stdin := s.stdin
	st := s.status
	s.mu.Unlock()

	if st != "running" || stdin == nil {
		return fmt.Errorf("terminal session is not running")
	}
	_, err := io.WriteString(stdin, data)
	return err
}

func (s *Session) Interrupt() error {
	s.mu.Lock()
	cmd := s.cmd
	s.mu.Unlock()

	if cmd == nil || cmd.Process == nil {
		return nil
	}
	pid := cmd.Process.Pid
	// Try soft Ctrl+C first; if running headless without console, kill tree and respawn fresh shell
	if err := sendCtrlC(pid); err != nil {
		s.emit("system", "\n[interrupting command and restarting shell session]\n")
		_ = killProcessTree(pid)
		if !s.closed.Load() {
			return s.spawn()
		}
	}
	return nil
}

func (s *Session) Resize(cols, rows int) {
	if cols > 0 && cols <= 500 {
		s.mu.Lock()
		s.Cols = cols
		s.mu.Unlock()
	}
	if rows > 0 && rows <= 200 {
		s.mu.Lock()
		s.Rows = rows
		s.mu.Unlock()
	}
}

func (s *Session) Info() SessionInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	pid := 0
	if s.cmd != nil && s.cmd.Process != nil {
		pid = s.cmd.Process.Pid
	}
	return SessionInfo{
		TermID:     s.ID,
		Shell:      s.Shell,
		CWD:        s.CWD,
		Cols:       s.Cols,
		Rows:       s.Rows,
		PID:        pid,
		Status:     s.status,
		ExitCode:   s.exitCode,
		CreatedAt:  s.CreatedAt.Unix(),
		LastActive: s.lastActive.Load(),
	}
}

func (s *Session) Close() {
	if s.closed.Swap(true) {
		return
	}
	s.mu.Lock()
	stdin := s.stdin
	cmd := s.cmd
	s.status = "closed"
	s.stdin = nil
	s.mu.Unlock()

	if stdin != nil {
		_ = stdin.Close()
	}
	if cmd != nil && cmd.Process != nil {
		_ = killProcessTree(cmd.Process.Pid)
	}
}

func (s *Session) emit(stream, data string) {
	if s.onOutput == nil || data == "" {
		return
	}
	s.onOutput(OutputEvent{
		Type:      "terminal_output",
		TermID:    s.ID,
		Stream:    stream,
		Data:      data,
		Seq:       s.seq.Add(1),
		Timestamp: time.Now().Unix(),
	})
}
