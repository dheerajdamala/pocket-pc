# PocketPC Self-Hosted Infrastructure

This directory contains self-hostable configuration for:
1. **PocketPC Signaling Server** (`signaling-server`)
2. **coturn STUN/TURN Relay** (`turnserver.conf`)
3. **WireGuard** (optional private overlay alternative)

## Quick Start (Docker Compose)

1. Copy `.env.example` to `.env` and set a strong `TURN_SECRET` (`openssl rand -hex 32`) and your `PUBLIC_IP` and `DOMAIN`.
2. Place your TLS certificate/key (e.g., from Let's Encrypt / Certbot) or terminate TLS via Caddy/Nginx in front of `signaling-server`.
3. Run:
   ```bash
   docker compose up -d
   ```

## Firewall Ports
- `443/tcp` (WSS Signaling via reverse proxy, and `turns://` if configured)
- `3478/udp` & `3478/tcp` (STUN/TURN)
- `49152-65535/udp` (TURN media relay range)
