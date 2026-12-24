# PocketPC Next Steps

## Ready for Real-World Validation
1. Deploy `infra/docker-compose.yml` (Signaling Server + `coturn`) behind TLS (`wss://`) on a public VM/VPS.
2. Install Windows Agent using `windows-agent/install.ps1 -SignalingUrl "wss://..."`.
3. Install `android-client/app/build/outputs/apk/debug/app-debug.apk` on a physical Android phone.
4. Execute the cross-network test matrix (same Wi-Fi, mobile data, different Wi-Fi, TURN relay fallback, Wi-Fi <-> cellular handoff) and record results in `TEST_RESULTS.md`.

## Remaining Enhancements
- Implement WASAPI loopback remote PC audio streaming (`windows-agent/internal/audio`) + Opus RTP track.
- Add CameraX/ML Kit live QR scanner to Android pairing dialog (currently accepts pasted QR JSON).
- Add release keystore signing configuration for Play Store / production release APK.
- Add Windows Inno Setup / WiX `.msi` wrapper around `install.ps1` if GUI installer is desired.
