# PocketPC v1.0.0 — Physical-Device Validation Guide

Use this guide on a real Windows 10/11 laptop and a physical Android phone (API 26+). Record actual results and evidence paths; do **not** mark any row PASS until physically executed.

## 1. Setup Steps

1. **Start Signaling Server** (local LAN or deployed VPS):
   - Local: `d:\pc control\signaling-server\signaling-server.exe` (listens on `:8443`).
   - Production: see [DEPLOYMENT.md](DEPLOYMENT.md) for TLS (`wss://`) + `coturn`.
2. **Install & Pair Windows Agent**:
   ```powershell
   cd "d:\pc control\windows-agent"
   .\install.ps1 -SignalingUrl "wss://<your-signaling-host>/ws"
   & "$env:LOCALAPPDATA\PocketPC\pocketpc-agent.exe" --pair --signaling "wss://<your-signaling-host>/ws"
   ```
3. **Install Android APK**:
   ```powershell
   adb install -r "d:\pc control\android-client\app\build\outputs\apk\debug\app-debug.apk"
   ```
   *(Or install the signed release APK once `POCKETPC_KEYSTORE_*` signing is completed.)*
4. **Release Signing Steps (when persistent keystore is ready)**:
   ```powershell
   $env:POCKETPC_KEYSTORE_PATH="C:\path\to\pocketpc-release.jks"
   $env:POCKETPC_KEYSTORE_PASSWORD="<keystore-password>"
   $env:POCKETPC_KEY_ALIAS="<key-alias>"
   $env:POCKETPC_KEY_PASSWORD="<key-password>"
   cd "d:\pc control\android-client"
   .\gradlew assembleRelease
   & "$env:LOCALAPPDATA\Android\Sdk\build-tools\35.0.0\apksigner.bat" verify --verbose --print-certs "app\build\outputs\apk\release\app-release.apk"
   ```

## 2. Physical Test Evidence Table

| Test Name | Expected Result | Actual Result | Status | Evidence Path |
| :--- | :--- | :--- | :--- | :--- |
| QR Camera Pairing | Camera scans QR, `pair_ack` verified, laptop saved | — | PENDING | — |
| Manual JSON Pairing Fallback | Pasting QR JSON pairs securely | — | PENDING | — |
| Identity Persistence & Revocation | Paired state survives restart; `--revoke` blocks reconnect | — | PENDING | — |
| Remote Desktop Stream (Same Wi-Fi) | Live Windows desktop renders, `>=25 FPS` target | — | PENDING | — |
| Mouse, Keyboard & Shortcuts | Click, right-click, double-click, scroll, typing, `Ctrl+C`/`Alt+Tab`/`Win+D` work | — | PENDING | — |
| Multi-Monitor & Landscape | Fullscreen landscape, zoom/pan, accurate touch mapping | — | PENDING | — |
| Files Browse, Upload & Download | Drives listed, file uploaded/downloaded via SAF with matching SHA-256 | — | PENDING | — |
| Files Security & Resume | Protected path rejected; interrupted transfer resumes cleanly | — | PENDING | — |
| Terminal (PowerShell & CMD) | Persistent state across commands, live output, interrupt works | — | PENDING | — |
| Apps & Process Management | Running apps listed, launch/focus/min/max work, critical PID protected | — | PENDING | — |
| Monitoring, Services & Power | CPU/RAM/Battery match Task Manager; critical service & confirm dialogs enforce safety | — | PENDING | — |
| Clipboard Sync | Denied when disabled; bidirectional sync without loop when enabled | — | PENDING | — |
| Mobile Data / Different Wi-Fi (Direct P2P) | WebRTC connects across external networks (`srflx` candidate pair) | — | PENDING | — |
| TURN Relay Fallback (`coturn`) | Selected candidate pair reports `relay` type | — | PENDING | — |
| Disconnect / Network Switch / Reconnect | Recovers cleanly after Wi-Fi <-> 4G/5G toggle or agent restart | — | PENDING | — |
