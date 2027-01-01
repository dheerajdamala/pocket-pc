package input

import (
	"encoding/json"
	"fmt"
	"sync"
	"time"
)

type ControlMessage struct {
	Type      string   `json:"type"`
	Seq       uint64   `json:"seq,omitempty"`
	Timestamp int64    `json:"timestamp,omitempty"`
	X         float64  `json:"x,omitempty"`
	Y         float64  `json:"y,omitempty"`
	Button    string   `json:"button,omitempty"`
	Action    string   `json:"action,omitempty"`
	DX        int      `json:"dx,omitempty"`
	DY        int      `json:"dy,omitempty"`
	VK        uint16   `json:"vk,omitempty"`
	Key       string   `json:"key,omitempty"`
	Modifiers []string `json:"modifiers,omitempty"`
	Combo     string   `json:"combo,omitempty"`
	Width     int      `json:"width,omitempty"`
	Height    int      `json:"height,omitempty"`
	FPS       int      `json:"fps,omitempty"`
	Bitrate   int      `json:"bitrate_kbps,omitempty"`
	Monitor   int      `json:"monitor,omitempty"`
	Source    string   `json:"source,omitempty"`
	Device    string   `json:"device,omitempty"`
	Enabled   bool     `json:"enabled,omitempty"`
}

// RateLimiter bounds input events per second to protect the host.
type RateLimiter struct {
	mu     sync.Mutex
	tokens float64
	last   time.Time
	rate   float64
	burst  float64
}

func NewRateLimiter(ratePerSec, burst float64) *RateLimiter {
	return &RateLimiter{
		tokens: burst,
		last:   time.Now(),
		rate:   ratePerSec,
		burst:  burst,
	}
}

func (r *RateLimiter) Allow() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	elapsed := now.Sub(r.last).Seconds()
	if elapsed > 0 {
		r.tokens += elapsed * r.rate
		if r.tokens > r.burst {
			r.tokens = r.burst
		}
		r.last = now
	}
	if r.tokens < 1.0 {
		return false
	}
	r.tokens -= 1.0
	return true
}

func ParseAndValidate(raw []byte) (*ControlMessage, error) {
	if len(raw) == 0 || len(raw) > 4096 {
		return nil, fmt.Errorf("invalid control message size: %d", len(raw))
	}
	var msg ControlMessage
	if err := json.Unmarshal(raw, &msg); err != nil {
		return nil, fmt.Errorf("malformed control json: %w", err)
	}

	switch msg.Type {
	case "mouse_move":
		if msg.X < 0 || msg.X > 1 || msg.Y < 0 || msg.Y > 1 {
			return nil, fmt.Errorf("mouse_move coordinates out of range [0,1]")
		}
	case "mouse_button":
		if msg.X < 0 || msg.X > 1 || msg.Y < 0 || msg.Y > 1 {
			return nil, fmt.Errorf("mouse_button coordinates out of range [0,1]")
		}
		switch msg.Button {
		case "left", "right", "middle":
		default:
			return nil, fmt.Errorf("invalid mouse button: %s", msg.Button)
		}
		switch msg.Action {
		case "down", "up", "click", "double_click":
		default:
			return nil, fmt.Errorf("invalid mouse action: %s", msg.Action)
		}
	case "mouse_scroll":
		if msg.DX < -2400 || msg.DX > 2400 || msg.DY < -2400 || msg.DY > 2400 {
			return nil, fmt.Errorf("scroll delta out of bounds")
		}
	case "key_event":
		switch msg.Action {
		case "down", "up", "press":
		default:
			return nil, fmt.Errorf("invalid key action: %s", msg.Action)
		}
		if msg.VK == 0 || msg.VK > 0xFE {
			return nil, fmt.Errorf("invalid virtual key code: %d", msg.VK)
		}
	case "shortcut":
		switch msg.Combo {
		case "ctrl+c", "ctrl+v", "ctrl+x", "ctrl+z", "alt+tab", "win+d", "ctrl+shift+esc",
			"vol_up", "vol_down", "vol_mute", "media_play_pause", "media_next", "media_prev":
		default:
			return nil, fmt.Errorf("unsupported shortcut: %s", msg.Combo)
		}
	case "quality_hint":
		if msg.Width < 320 || msg.Width > 3840 || msg.Height < 240 || msg.Height > 2160 {
			return nil, fmt.Errorf("invalid quality_hint resolution")
		}
	case "select_monitor":
		if msg.Monitor < 0 || msg.Monitor > 15 {
			return nil, fmt.Errorf("invalid monitor index: %d", msg.Monitor)
		}
	case "list_cameras":
		// no extra params
	case "set_video_source":
		if msg.Source != "desktop" && msg.Source != "camera" {
			return nil, fmt.Errorf("invalid video source: %s", msg.Source)
		}
		if len(msg.Device) > 256 {
			return nil, fmt.Errorf("camera device name too long")
		}
		for _, r := range msg.Device {
			if r < 32 || r == '"' || r == '\n' || r == '\r' {
				return nil, fmt.Errorf("invalid characters in camera device name")
			}
		}
	case "set_privacy_mode":
		// boolean enabled flag; no extra validation needed
	default:
		return nil, fmt.Errorf("unknown control message type: %s", msg.Type)
	}

	return &msg, nil
}
