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
		{"msedge", "--app=" + url, "--window-size=480,780"},
		{"chrome", "--app=" + url, "--window-size=480,780"},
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
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>PocketPC</title>
<style>
  * { box-sizing: border-box; }
  body {
    background: radial-gradient(circle at top left, #132138 0%, #0b1018 55%, #080c12 100%);
    color: #e6edf7;
    font-family: "Segoe UI", system-ui, -apple-system, sans-serif;
    margin: 0;
    padding: 18px;
    min-height: 100vh;
  }
  .header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    margin-bottom: 16px;
  }
  .brand {
    display: flex;
    align-items: center;
    gap: 10px;
  }
  .logo {
    width: 38px;
    height: 38px;
    border-radius: 12px;
    background: linear-gradient(135deg, #4f9cf9, #2563eb);
    display: flex;
    align-items: center;
    justify-content: center;
    box-shadow: 0 6px 18px rgba(79, 156, 249, 0.35);
    font-weight: 800;
    font-size: 17px;
    color: #061529;
  }
  h1 { margin: 0; font-size: 20px; font-weight: 700; letter-spacing: -0.2px; }
  .sub { color: #8ea3be; font-size: 11px; margin-top: 1px; }
  .status-pill {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    padding: 5px 10px;
    border-radius: 99px;
    background: rgba(74, 222, 128, 0.12);
    border: 1px solid rgba(74, 222, 128, 0.3);
    color: #4ade80;
    font-size: 11px;
    font-weight: 600;
  }
  .dot {
    width: 7px;
    height: 7px;
    border-radius: 50%;
    background: #4ade80;
    box-shadow: 0 0 8px #4ade80;
  }
  .card {
    background: rgba(18, 25, 36, 0.92);
    border: 1px solid #223047;
    border-radius: 16px;
    padding: 15px 16px;
    margin-bottom: 12px;
    box-shadow: 0 6px 20px rgba(0, 0, 0, 0.25);
  }
  .card-title {
    display: flex;
    align-items: center;
    justify-content: space-between;
    font-size: 12px;
    font-weight: 700;
    text-transform: uppercase;
    letter-spacing: 0.6px;
    color: #8ea3be;
    margin-bottom: 10px;
  }
  .count-pill {
    background: #1a2433;
    color: #cbd5e1;
    padding: 2px 8px;
    border-radius: 99px;
    font-size: 11px;
    letter-spacing: 0;
  }
  .kv {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding: 6px 0;
    border-bottom: 1px solid rgba(34, 48, 71, 0.65);
    font-size: 12px;
  }
  .kv:last-child { border-bottom: none; padding-bottom: 0; }
  .kv .k { color: #8ea3be; flex-shrink: 0; }
  .kv .v {
    color: #e6edf7;
    font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
    font-size: 11.5px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .copy-btn {
    width: auto;
    padding: 3px 8px;
    font-size: 10.5px;
    border-radius: 7px;
    background: #1d293b;
    color: #cbd5e1;
    border: 1px solid #2b3a52;
    font-weight: 600;
    flex-shrink: 0;
  }
  .copy-btn:hover { background: #26354d; }
  button {
    background: linear-gradient(135deg, #4f9cf9, #38bdf8);
    color: #061529;
    border: none;
    border-radius: 12px;
    padding: 11px 16px;
    font-weight: 700;
    cursor: pointer;
    width: 100%;
    font-size: 13.5px;
    transition: transform 0.08s ease, opacity 0.15s ease;
  }
  button:hover { opacity: 0.94; }
  button:active { transform: scale(0.99); }
  .btn-secondary {
    background: #1a2433;
    color: #e6edf7;
    border: 1px solid #2b3a52;
    font-weight: 600;
  }
  .btn-danger {
    background: rgba(239, 68, 68, 0.14);
    color: #fca5a5;
    border: 1px solid rgba(239, 68, 68, 0.35);
    padding: 5px 10px;
    width: auto;
    font-size: 11.5px;
    border-radius: 8px;
  }
  .btn-danger:hover { background: rgba(239, 68, 68, 0.25); }
  .qr-box {
    text-align: center;
    margin-top: 14px;
    display: none;
    padding-top: 12px;
    border-top: 1px solid rgba(34, 48, 71, 0.65);
  }
  .qr-frame {
    display: inline-block;
    background: #ffffff;
    padding: 12px;
    border-radius: 16px;
    box-shadow: 0 8px 28px rgba(79, 156, 249, 0.22);
  }
  .qr-frame img { display: block; border-radius: 6px; }
  .timer {
    margin-top: 8px;
    font-size: 12px;
    font-weight: 600;
    color: #38bdf8;
  }
  .dev {
    display: flex;
    justify-content: space-between;
    align-items: center;
    gap: 10px;
    padding: 9px 0;
    border-bottom: 1px solid rgba(34, 48, 71, 0.65);
  }
  .dev:last-child { border-bottom: none; padding-bottom: 0; }
  .dev-left { display: flex; align-items: center; gap: 10px; min-width: 0; }
  .avatar {
    width: 32px;
    height: 32px;
    border-radius: 10px;
    background: #1a283d;
    border: 1px solid #2b3f5e;
    display: flex;
    align-items: center;
    justify-content: center;
    font-size: 13px;
    font-weight: 700;
    color: #4f9cf9;
    flex-shrink: 0;
  }
  .dev-name { font-size: 13px; font-weight: 600; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .muted { color: #8ea3be; font-size: 11.5px; }
  .badge {
    font-size: 10.5px;
    font-weight: 600;
    padding: 3px 9px;
    border-radius: 99px;
    background: rgba(239, 68, 68, 0.14);
    color: #fca5a5;
    border: 1px solid rgba(239, 68, 68, 0.3);
  }
  .footer {
    text-align: center;
    color: #64748b;
    font-size: 11px;
    margin-top: 8px;
  }
</style>
</head>
<body>
  <div class="header">
    <div class="brand">
      <div class="logo">P</div>
      <div>
        <h1>PocketPC</h1>
        <div class="sub">Remote Windows Host &middot; v1.0.0</div>
      </div>
    </div>
    <div class="status-pill"><span class="dot"></span>Ready</div>
  </div>

  <div class="card">
    <div class="card-title"><span>This PC</span></div>
    <div id="info" class="muted">Loading host details...</div>
  </div>

  <div class="card">
    <div class="card-title"><span>Connect a Phone</span></div>
    <button onclick="genQR()">Show Pairing QR (Any Network)</button>
    <div id="qrBox" class="qr-box">
      <div class="qr-frame"><img id="qrImg" width="220" height="220" alt="Pairing QR" /></div>
      <div id="qrTimer" class="timer">Valid for 120s</div>
      <div class="muted" style="margin-top:3px;">Open PocketPC on Android &rarr; tap QR icon &rarr; scan</div>
    </div>
  </div>

  <div class="card">
    <div class="card-title">
      <span>Paired Android Devices</span>
      <span id="devCount" class="count-pill">0</span>
    </div>
    <div id="devices" class="muted">Loading...</div>
  </div>

  <div class="card">
    <div class="card-title"><span>Updates</span></div>
    <button class="btn-secondary" onclick="checkUpdate()">Check for Updates (v1.0.0)</button>
    <div id="updateMsg" class="muted" style="margin-top:8px;text-align:center;"></div>
  </div>

  <div class="footer">End-to-end encrypted &middot; Ed25519 + DTLS-SRTP</div>

<script>
const TOKEN = "__POCKETPC_CSRF__";
const HEADERS = { "X-PocketPC-Token": TOKEN, "Content-Type": "application/json" };
let qrCountdown = null;

function esc(s) {
  return String(s || "").replace(/[&<>"']/g, c => ({ "&":"&amp;", "<":"&lt;", ">":"&gt;", '"':"&quot;", "'":"&#39;" }[c]));
}

async function copyText(val, btn) {
  try {
    await navigator.clipboard.writeText(val);
    const old = btn.textContent;
    btn.textContent = "Copied!";
    setTimeout(() => btn.textContent = old, 1400);
  } catch (_) {}
}

async function loadStatus() {
  const r = await fetch('/api/status', { headers: HEADERS });
  if (!r.ok) return;
  const d = await r.json();
  const rows = [
    '<div class="kv"><span class="k">Name</span><span class="v">' + esc(d.device_name) + '</span></div>',
    '<div class="kv"><span class="k">Signaling</span><span class="v" title="' + esc(d.signaling_url) + '">' + esc(d.signaling_url.replace(/^wss?:\/\//,'')) + '</span></div>'
  ];
  if (d.mac_address) {
    rows.push('<div class="kv"><span class="k">MAC (WoL)</span><span class="v">' + esc(d.mac_address) + '</span><button class="copy-btn" onclick="copyText(\'' + esc(d.mac_address) + '\', this)">Copy</button></div>');
  }
  rows.push('<div class="kv"><span class="k">Device ID</span><span class="v" title="' + esc(d.device_id) + '">' + esc(d.device_id.slice(0,16)) + '&hellip;</span><button class="copy-btn" onclick="copyText(\'' + esc(d.device_id) + '\', this)">Copy</button></div>');
  document.getElementById('info').innerHTML = rows.join('');

  const list = d.devices || [];
  document.getElementById('devCount').textContent = list.length;
  const el = document.getElementById('devices');
  if (list.length === 0) {
    el.innerHTML = '<div style="text-align:center;padding:8px 0;">No phones paired yet. Click above to generate a QR code.</div>';
    return;
  }
  el.innerHTML = list.map(dev => {
    const initial = esc((dev.device_name || "P").slice(0, 1).toUpperCase());
    const right = dev.revoked
      ? '<span class="badge">Revoked</span>'
      : '<button class="btn-danger" onclick="revoke(\'' + esc(dev.device_id) + '\', \'' + esc(dev.device_name) + '\')">Revoke</button>';
    return '<div class="dev"><div class="dev-left"><div class="avatar">' + initial + '</div><div style="min-width:0;"><div class="dev-name">' + esc(dev.device_name) + '</div><div class="muted">' + esc(dev.device_id.slice(0,18)) + '&hellip;</div></div></div>' + right + '</div>';
  }).join('');
}

async function genQR() {
  const r = await fetch('/api/pair-qr', { method: 'POST', headers: HEADERS });
  if (!r.ok) return;
  const d = await r.json();
  document.getElementById('qrImg').src = 'data:image/png;base64,' + d.qr_png_b64;
  document.getElementById('qrBox').style.display = 'block';
  if (qrCountdown) clearInterval(qrCountdown);
  let secs = 120;
  const tEl = document.getElementById('qrTimer');
  const tick = () => {
    if (secs <= 0) {
      clearInterval(qrCountdown);
      tEl.textContent = 'QR expired — click above to refresh';
      tEl.style.color = '#f87171';
      return;
    }
    const m = Math.floor(secs / 60);
    const s = String(secs % 60).padStart(2, '0');
    tEl.style.color = secs <= 20 ? '#fbbf24' : '#38bdf8';
    tEl.textContent = 'Expires in ' + m + ':' + s;
    secs--;
  };
  tick();
  qrCountdown = setInterval(tick, 1000);
}

async function revoke(id, name) {
  if (!confirm('Revoke access for "' + name + '"?\nIt will need to re-scan a QR code to connect again.')) return;
  await fetch('/api/revoke', { method: 'POST', headers: HEADERS, body: JSON.stringify({ device_id: id }) });
  loadStatus();
}

async function checkUpdate() {
  const el = document.getElementById('updateMsg');
  el.textContent = 'Checking GitHub Releases...';
  const r = await fetch('/api/check-update', { headers: HEADERS });
  if (!r.ok) { el.textContent = 'Could not check for updates right now.'; return; }
  const d = await r.json();
  if (d.update_available) {
    const link = d.setup_asset_url || d.release_url;
    el.innerHTML = 'Update available: <b>v' + esc(d.latest_version) + '</b> &mdash; <a style="color:#4f9cf9;font-weight:600;" href="' + esc(link) + '" target="_blank">Download</a>';
  } else {
    el.innerHTML = '<span style="color:#4ade80;">&#10003;</span> You are up to date (v' + esc(d.current_version) + ')';
  }
}

loadStatus();
setInterval(loadStatus, 4000);
</script>
</body>
</html>`
