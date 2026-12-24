# PocketPC v1.0.0 — Public Networking & VPS Deployment Guide

## 1. Minimum VPS Requirements
- **OS:** Ubuntu 22.04 / 24.04 LTS (1 vCPU, 1 GB RAM, 20 GB SSD)
- **Public IPv4 address** (required for `coturn` relay)
- **DNS A record:** e.g., `pocketpc.yourdomain.com -> <VPS_PUBLIC_IP>`

## 2. Firewall Ports
| Port / Proto | Purpose |
| :--- | :--- |
| `443/tcp` | WSS Signaling via TLS reverse proxy (Caddy/Nginx) |
| `3478/udp`, `3478/tcp` | STUN / TURN |
| `5349/tcp` | TURNS (optional TLS-wrapped TURN) |
| `49152-65535/udp` | TURN media relay allocation range |

## 3. Generate Secrets & Deploy Stack
```bash
cd infra
export DOMAIN=pocketpc.yourdomain.com
export TURN_SECRET=$(openssl rand -hex 32)   # Never commit this secret
docker compose up -d
```
Ephemeral TURN credentials are generated per authenticated signaling session by `signaling-server` using HMAC-SHA1 (`use-auth-secret`) with `POCKETPC_TURN_TTL=3600` (1 hour). Static TURN passwords are never embedded in clients.

## 4. TLS Certificate Setup (Caddy example)
```caddyfile
pocketpc.yourdomain.com {
    reverse_proxy 127.0.0.1:8443
}
```
Caddy automatically provisions and renews Let's Encrypt TLS certificates for `wss://pocketpc.yourdomain.com/ws`.

## 5. Endpoint Configuration
- **Windows Agent:** `pocketpc-agent.exe --pair --signaling "wss://pocketpc.yourdomain.com/ws"`
- **Android Client:** Automatically receives `signaling_url` and `ice_servers` (STUN + ephemeral TURN) inside the QR payload and `auth_ok`.

## 6. Verifying Direct P2P vs TURN Relay
- Check the Android Desktop tab status pill (`Live (host/host)`, `Live (srflx/srflx)`, or `Live (relay/relay)` / `Windows Agent` log `ICE connection state changed`).
- Only mark **TURN tested** when the selected candidate pair actually contains a `relay` candidate.
- Do not expose unauthenticated RDP (`3389`), WinRM (`5985/5986`), or raw PowerShell ports.
