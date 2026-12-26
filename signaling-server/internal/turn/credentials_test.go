package turn

import (
	"testing"
	"time"
)

func TestBuildICEServers_StaticCredentials(t *testing.T) {
	cfg := Config{
		STUNURLs:       []string{"stun:stun.l.google.com:19302"},
		TURNURLs:       []string{"turn:global.relay.metered.ca:80", "turns:global.relay.metered.ca:443?transport=tcp"},
		TURNUsername:   "testuser",
		TURNCredential: "testpass",
	}

	got := BuildICEServers(cfg, "dev-1", time.Unix(1700000000, 0))
	if len(got) != 2 {
		t.Fatalf("expected 2 ice server entries, got %d", len(got))
	}
	if got[1].Username != "testuser" || got[1].Credential != "testpass" {
		t.Fatalf("unexpected static TURN credentials: %+v", got[1])
	}
}

func TestBuildICEServers_SecretTakesPrecedence(t *testing.T) {
	cfg := Config{
		STUNURLs:       []string{"stun:stun.l.google.com:19302"},
		TURNURLs:       []string{"turn:turn.example.com:3478"},
		TURNSecret:     "shared-secret",
		TURNUsername:   "staticuser",
		TURNCredential: "staticpass",
		TTLSeconds:     3600,
	}

	got := BuildICEServers(cfg, "dev-1", time.Unix(1700000000, 0))
	if len(got) != 2 {
		t.Fatalf("expected 2 ice server entries, got %d", len(got))
	}
	if got[1].Username != "1700003600:dev-1" {
		t.Fatalf("expected ephemeral HMAC username, got %q", got[1].Username)
	}
}
