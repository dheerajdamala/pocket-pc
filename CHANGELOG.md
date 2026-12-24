# PocketPC Changelog

## v0.5.0 – Phases 5–8 (2026-12-24)
- Added `windows-agent/internal/monitoring`: real-time CPU, RAM, GPU, storage, network, battery, uptime, Windows services management (with critical service protection), and confirmed power controls (`lock`, `sleep`, `hibernate`, `restart`, `shutdown`, `cancel_shutdown`).
- Added `windows-agent/internal/clipboard`: permission-gated Win32 Unicode clipboard sync with SHA-256 anti-loop deduplication and 256 KiB cap.
- Wired `"system"` WebRTC DataChannel across Go agent and Android client (`SystemScreen.kt` + `SystemRepository`).
- Added `windows-agent/install.ps1`, `windows-agent/uninstall.ps1`, and `docs/DEPLOYMENT.md`.
- Built standalone `signaling-server.exe`, `pocketpc-agent.exe`, and Android debug APK.

## v0.4.0 – Phase 4 (2026-12-24)
- Added `windows-agent/internal/terminal` (8 modules) for persistent PowerShell/CMD sessions with process-tree cleanup.
- Added `windows-agent/internal/apps` for live process inspection, app launching, Win32 window control, and critical process guards.
- Added Android `TerminalScreen` and `AppsScreen`.

## v0.3.0 – Phase 3 (2026-12-24)
- Added `windows-agent/internal/files` (7 modules) with canonical path validation, reparse-point/junction escape rejection, pagination, search, CRUD, and chunked SHA-256 upload/download/resume.
- Added Android `FilesScreen` and `FilesRepository` with Storage Access Framework integration.

## v0.2.0 – Phase 2 (2026-12-24)
- Added DXGI Desktop Duplication (+GDI fallback), `h264_qsv`/`libx264` encoder, Win32 `SendInput`, Pion WebRTC `PeerConnection`, and Android `DesktopScreen`.

## v0.1.0 – Phase 1 (2026-12-24)
- Repository foundation, Ed25519 identity, QR pairing, Go WebSocket signaling server, Windows agent core, Android Compose client, and `coturn`/Docker infra.
