package main

import (
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/pocketpc/signaling-server/internal/server"
	"github.com/pocketpc/signaling-server/internal/turn"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))

	addr := envOr("POCKETPC_ADDR", "")
	if addr == "" {
		if port := os.Getenv("PORT"); port != "" {
			addr = ":" + port
		} else {
			addr = ":8443"
		}
	}
	tlsCert := os.Getenv("POCKETPC_TLS_CERT")
	tlsKey := os.Getenv("POCKETPC_TLS_KEY")

	ttl, _ := strconv.ParseInt(envOr("POCKETPC_TURN_TTL", "3600"), 10, 64)
	turnCfg := turn.Config{
		STUNURLs:       splitCSV(envOr("POCKETPC_STUN_URLS", "stun:stun.l.google.com:19302")),
		TURNURLs:       splitCSV(os.Getenv("POCKETPC_TURN_URLS")),
		TURNSecret:     os.Getenv("POCKETPC_TURN_SECRET"),
		TURNUsername:   os.Getenv("POCKETPC_TURN_USERNAME"),
		TURNCredential: os.Getenv("POCKETPC_TURN_CREDENTIAL"),
		TTLSeconds:     ttl,
	}

	hub := server.NewHub(logger, turnCfg)
	srv := &http.Server{
		Addr:              addr,
		Handler:           hub.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	logger.Info("starting pocketpc signaling server", "addr", addr, "tls", tlsCert != "" && tlsKey != "")
	var err error
	if tlsCert != "" && tlsKey != "" {
		err = srv.ListenAndServeTLS(tlsCert, tlsKey)
	} else {
		err = srv.ListenAndServe()
	}
	if err != nil {
		logger.Error("server exited", "err", err)
		os.Exit(1)
	}
}

func envOr(k, fallback string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return fallback
}

func splitCSV(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}
