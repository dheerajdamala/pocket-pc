# PocketPC Changelog

## v1.0.0-rc1 – Release Engineering & Hardening (2026-12-24)
- Bumped Android release metadata to `versionCode = 2`, `versionName = "1.0.0"`.
- Completed technical audit of all 3 `go vet` `unsafe.Pointer` warnings:
  - Added mapped-surface null pointer and `RowPitch < rowBytes` bounds guard in `windows-agent/internal/capture/dxgi_windows.go`.
  - Added `GlobalFree` cleanup on `SetClipboardData` failure in `windows-agent/internal/clipboard/clipboard.go`.
- Rebuilt and checksummed `pocketpc-agent.exe`, `app-debug.apk`, and `app-release-unsigned.apk`.

## v0.6.0 – Final Validation, QR Scanner & Audio Module (2026-12-24)
- Created baseline Git commit of Phases 1–8 working state.
- Added native Android camera QR code scanner (`com.journeyapps:zxing-android-embedded:4.3.0`, `CAMERA` permission, manual JSON fallback) in `PocketPCApp.kt`.
- Added env-driven release signing configuration (`POCKETPC_KEYSTORE_*`) in `android-client/app/build.gradle.kts`.
- Added `windows-agent/internal/audio` with permission gate, mute/volume controls, `dshow` device discovery, and Opus encoding pipeline.
- Updated final release matrix in `PROJECT_STATUS.md` and `TEST_RESULTS.md`.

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
