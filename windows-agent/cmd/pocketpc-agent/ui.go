package main

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os/exec"
	"strings"
	"syscall"
	"time"

	qrcode "github.com/skip2/go-qrcode"
	"github.com/pocketpc/windows-agent/internal/agent"
	"github.com/pocketpc/windows-agent/internal/updater"
	"github.com/pocketpc/windows-agent/internal/wol"
)

func startLocalUI(ag *agent.Agent, signalingURL string, logger *slog.Logger) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		logger.Error("failed to start local UI server", "err", err)
		return
	}
	tokBytes := make([]byte, 16)
	_, _ = rand.Read(tokBytes)
	csrfToken := hex.EncodeToString(tokBytes)

	uiURL := fmt.Sprintf("http://%s", ln.Addr().String())
	mux := http.NewServeMux()

	requireToken := func(w http.ResponseWriter, r *http.Request) bool {
		if r.Header.Get("X-PocketPC-Token") != csrfToken {
			http.Error(w, "forbidden", http.StatusForbidden)
			return false
		}
		return true
	}

	pageHTML := strings.ReplaceAll(uiHTML, "__POCKETPC_CSRF__", csrfToken)

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("X-Frame-Options", "DENY")
		_, _ = w.Write([]byte(pageHTML))
	})

	mux.HandleFunc("/api/status", func(w http.ResponseWriter, r *http.Request) {
		if !requireToken(w, r) {
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"device_name":   ag.DeviceName(),
			"device_id":     ag.DeviceID(),
			"signaling_url": signalingURL,
			"mac_address":   wol.PrimaryMAC(),
			"devices":       ag.Allowlist().List(),
		})
	})

	mux.HandleFunc("/api/pair-qr", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST required", http.StatusMethodNotAllowed)
			return
		}
		if !requireToken(w, r) {
			return
		}
		payload, _, err := ag.CreatePairingQR(120 * time.Second)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		rawJSON, _ := json.Marshal(payload)
		png, err := qrcode.Encode(string(rawJSON), qrcode.Medium, 280)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"pairing_id": payload.PairingID,
			"expires_at": payload.ExpiresAt,
			"qr_png_b64": base64.StdEncoding.EncodeToString(png),
		})
	})

	mux.HandleFunc("/api/revoke", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST required", http.StatusMethodNotAllowed)
			return
		}
		if !requireToken(w, r) {
			return
		}
		var body struct {
			DeviceID string `json:"device_id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		ok, err := ag.Allowlist().Revoke(body.DeviceID)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]bool{"revoked": ok})
	})

	mux.HandleFunc("/api/check-update", func(w http.ResponseWriter, r *http.Request) {
		if !requireToken(w, r) {
			return
		}
		res, err := updater.CheckLatest("", updater.CurrentVersion)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(res)
	})

	go func() {
		_ = http.Serve(ln, mux)
	}()

	go openAppWindow(uiURL)
	logger.Info("PocketPC control UI ready", "url", uiURL)
}

func openAppWindow(url string) {
	candidates := [][]string{
		{"msedge", "--app=" + url, "--window-size=460,720"},
		{"chrome", "--app=" + url, "--window-size=460,720"},
		{"rundll32", "url.dll,FileProtocolHandler", url},
	}
	for _, c := range candidates {
		cmd := exec.Command(c[0], c[1:]...)
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		if err := cmd.Start(); err == nil {
			return
		}
	}
}

const uiHTML = `<!doctype html>
<html>
<head>
<meta charset="utf-8">
<title>PocketPC</title>
<style>
  body { background:#0b1018; color:#e6edf7; font-family:Segoe UI,system-ui,sans-serif; margin:0; padding:20px; }
  .card { background:#121924; border:1px solid #1f2b3d; border-radius:14px; padding:16px; margin-bottom:14px; }
  h1 { margin:0 0 4px 0; font-size:22px; }
  .muted { color:#9fb0c7; font-size:12px; word-break:break-all; }
  button { background:#4f9cf9; color:#061529; border:none; border-radius:10px; padding:10px 16px; font-weight:600; cursor:pointer; width:100%; font-size:14px; }
  button:hover { opacity:0.92; }
  .btn-danger { background:#ef4444; color:#fff; padding:6px 10px; width:auto; font-size:12px; }
  .qr-box { text-align:center; margin-top:12px; display:none; }
  .qr-box img { background:#fff; padding:10px; border-radius:12px; }
  .dev { display:flex; justify-content:space-between; align-items:center; padding:8px 0; border-bottom:1px solid #1a2433; }
  .dev:last-child { border-bottom:none; }
  .badge { font-size:11px; padding:2px 8px; border-radius:99px; background:#14532d; color:#4ade80; }
  .badge.rev { background:#7f1d1d; color:#fca5a5; }
</style>
</head>
<body>
  <div class="card">
    <h1>PocketPC</h1>
    <div id="info" class="muted">Loading...</div>
  </div>
  <div class="card">
    <button onclick="genQR()">Show Pairing QR (Any Network)</button>
    <div id="qrBox" class="qr-box">
      <p class="muted">Scan once with PocketPC Android app (valid 120s)</p>
      <img id="qrImg" width="240" height="240" />
    </div>
  </div>
  <div class="card">
    <div style="font-weight:600;margin-bottom:8px;">Paired Android Devices</div>
    <div id="devices" class="muted">Loading...</div>
  </div>
  <div class="card">
    <button style="background:#1e293b;color:#e6edf7;" onclick="checkUpdate()">Check for Updates (v1.0.0)</button>
    <div id="updateMsg" class="muted" style="margin-top:8px;"></div>
  </div>
<script>
const TOKEN = "__POCKETPC_CSRF__";
const HEADERS = { "X-PocketPC-Token": TOKEN, "Content-Type": "application/json" };
async function loadStatus() {
  const r = await fetch('/api/status', { headers: HEADERS });
  if (!r.ok) return;
  const d = await r.json();
  document.getElementById('info').innerHTML =
    '<b>' + d.device_name + '</b><br>Signaling: ' + d.signaling_url +
    (d.mac_address ? '<br>MAC (WoL): ' + d.mac_address : '') +
    '<br>ID: ' + d.device_id;
  const el = document.getElementById('devices');
  if (!d.devices || d.devices.length === 0) {
    el.innerHTML = 'No devices paired yet.';
    return;
  }
  el.innerHTML = d.devices.map(dev => {
    const b = dev.revoked
      ? '<span class="badge rev">Revoked</span>'
      : '<button class="btn-danger" onclick="revoke(\''+dev.device_id+'\')">Revoke</button>';
    return '<div class="dev"><div><b>'+dev.device_name+'</b><div class="muted">'+dev.device_id.slice(0,18)+'...</div></div>'+b+'</div>';
  }).join('');
}
async function genQR() {
  const r = await fetch('/api/pair-qr', { method:'POST', headers: HEADERS });
  const d = await r.json();
  document.getElementById('qrImg').src = 'data:image/png;base64,' + d.qr_png_b64;
  document.getElementById('qrBox').style.display = 'block';
}
async function revoke(id) {
  await fetch('/api/revoke', { method:'POST', headers: HEADERS, body: JSON.stringify({device_id:id}) });
  loadStatus();
}
async function checkUpdate() {
  const el = document.getElementById('updateMsg');
  el.textContent = 'Checking GitHub Releases...';
  const r = await fetch('/api/check-update', { headers: HEADERS });
  if (!r.ok) { el.textContent = 'Update check failed.'; return; }
  const d = await r.json();
  if (d.update_available) {
    const link = d.setup_asset_url || d.release_url;
    el.innerHTML = 'Update available: <b>v' + d.latest_version + '</b> — <a style="color:#4f9cf9" href="' + link + '" target="_blank">Download</a>';
  } else {
    el.textContent = 'Up to date (v' + d.current_version + ')';
  }
}
loadStatus();
setInterval(loadStatus, 4000);
</script>
</body>
</html>`
