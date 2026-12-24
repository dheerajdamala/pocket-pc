# PocketPC

**PocketPC** is a secure, self-hosted, worldwide remote PC control system that lets you control your Windows laptop from your Android phone over any network (same Wi-Fi, mobile data, different Wi-Fi networks, CGNAT/symmetric NAT).

## Repository Structure

```
pocketpc/
├── android-client/          # Native Android app (Kotlin, Jetpack Compose, Material 3, MVVM)
├── windows-agent/           # Lightweight Windows background agent (Go)
├── signaling-server/        # Self-hosted WebSocket signaling & auth relay (Go)
├── infra/                   # Self-hosted coturn TURN/STUN, Docker Compose, WireGuard guide
├── docs/                    # Architecture, protocol specs, setup & troubleshooting guides
├── PROJECT_STATUS.md        # Phase-by-phase implementation status
├── TEST_RESULTS.md          # Recorded test execution results
├── SECURITY.md              # Threat model & security controls
└── NEXT_STEPS.md            # Roadmap & upcoming work
```

## Current Phase

**Phase 1 – Architecture and Foundation**: Repository structure, protocol design, security threat model, Go signaling server, Windows agent identity/pairing/signaling core, and Android client foundation.

See [PROJECT_STATUS.md](PROJECT_STATUS.md) and [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) for details.
