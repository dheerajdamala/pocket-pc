package terminal

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type Policy struct {
	MaxConcurrentSessions int
	MaxInputBytes         int
	MaxOutputChunkBytes   int
	IdleTimeout           time.Duration
	MaxCommandsPerSecond  float64
	BurstCommands         float64
}

func DefaultPolicy() Policy {
	return Policy{
		MaxConcurrentSessions: 6,
		MaxInputBytes:         16 * 1024,
		MaxOutputChunkBytes:   32 * 1024,
		IdleTimeout:           30 * time.Minute,
		MaxCommandsPerSecond:  20,
		BurstCommands:         40,
	}
}

func ValidateShell(shell string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(shell)) {
	case "", "powershell", "pwsh":
		return "powershell", nil
	case "cmd", "command":
		return "cmd", nil
	default:
		return "", fmt.Errorf("unsupported shell: %s (expected powershell or cmd)", shell)
	}
}

func ValidateCWD(cwd string) (string, error) {
	if strings.TrimSpace(cwd) == "" {
		home, err := os.UserHomeDir()
		if err != nil || home == "" {
			return `C:\`, nil
		}
		return home, nil
	}
	if strings.ContainsRune(cwd, 0) {
		return "", fmt.Errorf("invalid null byte in cwd")
	}
	clean, err := filepath.Abs(filepath.Clean(cwd))
	if err != nil {
		return "", fmt.Errorf("invalid cwd: %w", err)
	}
	info, err := os.Stat(clean)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("cwd does not exist or is not a directory: %s", clean)
	}
	return clean, nil
}

type RateLimiter struct {
	mu     sync.Mutex
	tokens float64
	last   time.Time
	rate   float64
	burst  float64
}

func NewRateLimiter(rate, burst float64) *RateLimiter {
	if rate <= 0 {
		rate = 20
	}
	if burst <= 0 {
		burst = 40
	}
	return &RateLimiter{
		tokens: burst,
		last:   time.Now(),
		rate:   rate,
		burst:  burst,
	}
}

func (rl *RateLimiter) Allow() bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	now := time.Now()
	elapsed := now.Sub(rl.last).Seconds()
	if elapsed > 0 {
		rl.tokens += elapsed * rl.rate
		if rl.tokens > rl.burst {
			rl.tokens = rl.burst
		}
		rl.last = now
	}
	if rl.tokens < 1.0 {
		return false
	}
	rl.tokens -= 1.0
	return true
}
