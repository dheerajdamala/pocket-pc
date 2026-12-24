# PocketPC System Architecture

## 1. Overview

PocketPC enables low-latency, end-to-end authenticated remote control of a Windows laptop from an Android phone across arbitrary networks without requiring manual router port forwarding or mandatory paid cloud services.

The system consists of three primary components plus optional self-hosted NAT-traversal infrastructure:

1. **Windows Agent (`windows-agent`)**: A modular Go service running in the background on the Windows laptop. It manages device identity (Ed25519), QR-code pairing, device allowlisting, signaling connectivity, and (in subsequent phases) desktop capture, input injection, file transfer, terminal sessions, application management, and system telemetry.
2. **Android Client (`android-client`)**: A native Kotlin + Jetpack Compose (Material 3, MVVM) application on Android. It stores its own Ed25519 identity keypair in Android Keystore / encrypted preferences, pairs via QR code, authenticates mutually with the Windows Agent, and renders the remote control UI.
3. **Signaling Server (`signaling-server`)**: A lightweight, stateless-friendly Go WebSocket server over TLS (`wss://`) that handles device registration, challenge-response authentication, ephemeral pairing session lookup, SDP/ICE candidate relay, and short-lived coturn REST credentials.
4. **STUN / TURN Infrastructure (`infra`)**: Public/self-hosted STUN for NAT discovery and self-hosted `coturn` for TURN relay fallback when direct P2P WebRTC fails (e.g., symmetric NAT or restrictive carrier firewalls). WireGuard is supported as an optional private mesh overlay.

## 2. Architecture Diagram

```
+----------------------------------+          +----------------------------------+
|         Android Client           |          |          Windows Agent           |
|   (Kotlin / Jetpack Compose)     |          |              (Go)                |
|                                  |          |                                  |
|  - Ed25519 Identity Keypair      |          |  - Ed25519 Identity Keypair      |
|  - QR Pairing Scanner            |          |  - QR Pairing Generator          |
|  - MVVM + Coroutines             |          |  - Allowlist & Audit Logger      |
|  - WebRTC Android SDK            |          |  - Desktop Duplication / SendInput|
|  - Encrypted DataChannels        |          |  - Files / PowerShell / Telemetry|
+----------------+-----------------+          +-----------------+----------------+
                 |                                              |
                 |  1. Mutual Auth & SDP/ICE (WSS / TLS)        |
                 +----------------------+-----------------------+
                                        |
                                        v
                        +-------------------------------+
                        |   Self-Hosted Signaling       |
                        |   Server (Go + WebSocket)     |
                        |  - Challenge-Response Auth    |
                        |  - Rate Limit & Replay Guard  |
                        |  - Ephemeral TURN Credentials |
                        +-------------------------------+
                                        |
                 +----------------------+-----------------------+
                 | 2. ICE Connectivity Checks (STUN / TURN)     |
                 v                                              v
+-------------------------------------------------------------------------------+
|                     WebRTC PeerConnection (DTLS-SRTP)                         |
|                                                                               |
|  Path A (Preferred): Direct P2P UDP/TCP via STUN hole-punching                |
|  Path B (Fallback):  Relayed via self-hosted coturn (TURNS/UDP/TCP)           |
|  Path C (Optional):  Direct over WireGuard private tunnel                     |
|                                                                               |
|  Media Tracks:  Video (Desktop H.264/VP8), Audio (Opus)                       |
|  DataChannels:  control (ordered), files (chunked), terminal, telemetry       |
+-------------------------------------------------------------------------------+
```

## 3. Technology Justification

| Component | Choice | Justification |
| :--- | :--- | :--- |
| **Android Client** | Kotlin + Jetpack Compose + MVVM + Material 3 | Modern declarative UI, lifecycle-aware coroutines, strong type safety, and native WebRTC SDK integration. |
| **Windows Agent** | Go | Single-binary deployment, low idle memory/CPU footprint, direct Windows syscall/Win32 API interop (`golang.org/x/sys/windows`), goroutines for concurrent channels, and native `pion/webrtc` support in Phase 2+. |
| **Signaling Server** | Go (`gorilla/websocket` / `nhooyr.io/websocket`) | High concurrency, tiny memory footprint (~15 MB RAM), easy to self-host on any \$4–\$5/mo VPS, Oracle Cloud Free Tier, or home server with reverse proxy TLS. |
| **Transport** | WebRTC (DTLS-SRTP + SCTP DataChannels) | Built-in ICE NAT traversal, automatic congestion control / adaptive bitrate, mandatory DTLS encryption, and multiplexed low-latency media + reliable/unreliable data channels. |
| **NAT Relay** | `coturn` (STUN/TURN) | Industry-standard open-source TURN server supporting time-limited HMAC-SHA1 REST credentials (`use-auth-secret`) and TLS (`turns://` on port 443) for restrictive networks. |

## 4. Network Connectivity Strategy

1. **Zero-Port-Forwarding Default**: Both the Windows Agent and Android Client initiate outbound HTTPS/WSS connections to the Signaling Server. Neither device needs a public IP or router port forwarding.
2. **ICE Candidate Gathering**:
   - **Host candidates**: Used automatically when both devices are on the same LAN/Wi-Fi or connected via WireGuard.
   - **Server-Reflexive (srflx) candidates via STUN**: Discovers public IP:port mapping for hole-punching across home Wi-Fi and mobile data.
   - **Relayed candidates via `coturn` TURN**: When symmetric NATs, carrier-grade NAT (CGNAT), or enterprise firewalls block direct UDP hole-punching, ICE seamlessly falls back to `coturn` over UDP, TCP, or TLS-443.
3. **Ephemeral TURN Credentials**: The Signaling Server generates short-lived (e.g., 1-hour TTL) HMAC-SHA1 TURN credentials per authenticated session so static TURN passwords are never embedded in clients.
4. **Resilience & Reconnection**:
   - Windows Agent monitors network interface changes and automatically reconnects to the Signaling Server with exponential backoff + jitter.
   - WebRTC ICE restarts recover active sessions when the Android phone switches between Wi-Fi and 4G/5G mobile data.

## 5. Unavoidable Infrastructure Requirements

While PocketPC avoids paid SaaS dependencies, **worldwide connectivity across arbitrary NATs** physically requires at least one publicly reachable endpoint for:
- **Signaling Server**: Must be reachable by both devices to exchange SDP/ICE messages (can be self-hosted on a free-tier cloud VM, a \$4 VPS, or a home server with a Cloudflare Tunnel / reverse proxy).
- **TURN Relay (`coturn`)**: Required only as a fallback when direct P2P fails (symmetric NAT / restrictive mobile carriers). Must run on a host with a public IPv4 address (and open UDP/TCP ports, including 443/TLS for strict firewalls).
- *Optional alternative*: If both devices run **WireGuard** connected to a shared peer/VPS, PocketPC can connect directly over the WireGuard tunnel without needing TURN.
