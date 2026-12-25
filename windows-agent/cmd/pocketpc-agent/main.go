package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/pocketpc/windows-agent/internal/agent"
)

func main() {
	var (
		dataDir      = flag.String("data-dir", defaultDataDir(), "Directory for identity, allowlist, and audit logs")
		signalingURL = flag.String("signaling", envOr("POCKETPC_SIGNALING_URL", "wss://pocketpc-signaling.onrender.com/ws"), "Signaling WebSocket URL")
		deviceName   = flag.String("name", "", "Display name for this Windows laptop")
		pairMode        = flag.Bool("pair", false, "Generate a QR code for pairing and wait for connection")
		showUI          = flag.Bool("ui", false, "Open the PocketPC desktop control window with QR button and device list")
		requireApproval = flag.Bool("require-approval", false, "Prompt [y/N] on stdin before allowing paired devices to connect")
		targetFPS       = flag.Int("fps", 30, "Target remote desktop capture/encode FPS")
		listDevices  = flag.Bool("list-devices", false, "List paired devices and exit")
		revokeID     = flag.String("revoke", "", "Revoke a paired device by device_id and exit")
	)
	flag.Parse()

	// Single-instance guard for background/UI mode (skip for one-shot CLI queries)
	if !*listDevices && *revokeID == "" {
		if h, exists := acquireSingleInstance(`Local\PocketPCAgent_SingleInstance`); exists {
			fmt.Println("PocketPC Agent is already running.")
			return
		} else if h != 0 {
			defer syscall.CloseHandle(h)
		}
	}

	// Sanitize signaling URL
	sig := strings.TrimSpace(*signalingURL)
	if !strings.HasPrefix(sig, "ws://") && !strings.HasPrefix(sig, "wss://") {
		sig = "wss://pocketpc-signaling.onrender.com/ws"
	}
	*signalingURL = sig

	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	ag, err := agent.New(agent.Config{
		DataDir:         *dataDir,
		DeviceName:      *deviceName,
		SignalingURL:    *signalingURL,
		RequireApproval: *requireApproval,
		TargetFPS:       *targetFPS,
	}, logger)
	if err != nil {
		logger.Error("failed to initialize agent", "err", err)
		os.Exit(1)
	}

	if *listDevices {
		devices := ag.Allowlist().List()
		if len(devices) == 0 {
			fmt.Println("No paired devices.")
			return
		}
		for _, d := range devices {
			status := "active"
			if d.Revoked {
				status = "revoked"
			}
			fmt.Printf("%s\t%s\t[%s]\tpaired=%s\n", d.DeviceID, d.DeviceName, status, d.PairedAt.Format(time.RFC3339))
		}
		return
	}

	if *revokeID != "" {
		found, err := ag.Allowlist().Revoke(*revokeID)
		if err != nil {
			logger.Error("revoke failed", "err", err)
			os.Exit(1)
		}
		if !found {
			fmt.Printf("Device %s not found.\n", *revokeID)
			os.Exit(1)
		}
		fmt.Printf("Device %s revoked.\n", *revokeID)
		return
	}

	fmt.Printf("PocketPC Windows Agent\n")
	fmt.Printf("Device Name : %s\n", ag.DeviceName())
	fmt.Printf("Device ID   : %s\n", ag.DeviceID())
	fmt.Printf("Signaling   : %s\n\n", *signalingURL)

	if *pairMode {
		payload, qrStr, err := ag.CreatePairingQR(120 * time.Second)
		if err != nil {
			logger.Error("failed to create pairing QR", "err", err)
			os.Exit(1)
		}
		fmt.Println("Scan this QR code in the PocketPC Android app (valid for 120 seconds):")
		fmt.Println(qrStr)
		fmt.Printf("Pairing ID: %s\n\n", payload.PairingID)
	}

	if *showUI {
		startLocalUI(ag, *signalingURL, logger)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	defer ag.TerminateAllSessions("agent_shutdown")
	ag.Run(ctx)
}

func defaultDataDir() string {
	cfgDir, err := os.UserConfigDir()
	if err != nil {
		return ".pocketpc"
	}
	return filepath.Join(cfgDir, "PocketPC")
}

func envOr(k, fallback string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return fallback
}
