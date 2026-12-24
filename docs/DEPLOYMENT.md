# PocketPC Deployment & Operations Guide

## 1. Self-Hosted Infrastructure (Signaling + TURN)

PocketPC requires a publicly reachable signaling server for worldwide access across arbitrary NATs, and `coturn` for TURN relay fallback when direct peer-to-peer WebRTC fails (symmetric NAT / CGNAT).

```bash
cd infra
export DOMAIN=pocketpc.yourdomain.com
export TURN_SECRET=$(openssl rand -hex 32)
docker compose up -d
```

Place Caddy, Nginx, or a Cloudflare Tunnel in front of port `8443` to terminate TLS (`wss://pocketpc.yourdomain.com/ws`).

### Required Firewall Ports
- `443/tcp`: WSS signaling (via reverse proxy)
- `3478/udp` & `3478/tcp`: STUN / TURN
- `49152-65535/udp`: TURN media relay range

## 2. Windows Agent Installation

Run as your normal Windows user (no admin required, never disables UAC or Windows Defender):

```powershell
cd "d:\pc control\windows-agent"
.\install.ps1 -SignalingUrl "wss://pocketpc.yourdomain.com/ws"
```

Pass `-AutoStart` only if you want PocketPC Agent to start when you sign in.

### Pairing & Device Management
```powershell
& "$env:LOCALAPPDATA\PocketPC\pocketpc-agent.exe" --pair --signaling "wss://pocketpc.yourdomain.com/ws"
& "$env:LOCALAPPDATA\PocketPC\pocketpc-agent.exe" --list-devices
& "$env:LOCALAPPDATA\PocketPC\pocketpc-agent.exe" --revoke <device_id>
```

### Uninstall
```powershell
.\uninstall.ps1
```

## 3. Android Installation
Install `android-client/app/build/outputs/apk/debug/app-debug.apk` on your Android phone (API 26+), tap the QR icon in the top bar, paste/scan the pairing payload, and connect.
