package turn

import (
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"fmt"
	"time"

	"github.com/pocketpc/signaling-server/internal/protocol"
)

// Config holds STUN/TURN server parameters.
type Config struct {
	STUNURLs       []string
	TURNURLs       []string
	TURNSecret     string
	TURNUsername   string
	TURNCredential string
	TTLSeconds     int64
}

// BuildICEServers returns STUN servers plus time-limited coturn REST credentials.
func BuildICEServers(cfg Config, deviceID string, now time.Time) []protocol.ICEServer {
	var servers []protocol.ICEServer

	if len(cfg.STUNURLs) > 0 {
		servers = append(servers, protocol.ICEServer{
			URLs: cfg.STUNURLs,
		})
	}

	if len(cfg.TURNURLs) > 0 && cfg.TURNSecret != "" {
		ttl := cfg.TTLSeconds
		if ttl <= 0 {
			ttl = 3600
		}
		expiry := now.Unix() + ttl
		username := fmt.Sprintf("%d:%s", expiry, deviceID)

		mac := hmac.New(sha1.New, []byte(cfg.TURNSecret))
		mac.Write([]byte(username))
		credential := base64.StdEncoding.EncodeToString(mac.Sum(nil))

		servers = append(servers, protocol.ICEServer{
			URLs:       cfg.TURNURLs,
			Username:   username,
			Credential: credential,
		})
	} else if len(cfg.TURNURLs) > 0 && cfg.TURNUsername != "" && cfg.TURNCredential != "" {
		servers = append(servers, protocol.ICEServer{
			URLs:       cfg.TURNURLs,
			Username:   cfg.TURNUsername,
			Credential: cfg.TURNCredential,
		})
	}

	return servers
}
