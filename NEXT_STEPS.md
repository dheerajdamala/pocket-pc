# PocketPC Next Steps (Before Production Release)

1. **Physical Device Testing**: Attach a real Android phone (`adb devices`), install `app-debug.apk` (or a keystore-signed `app-release.apk`), run `windows-agent/pocketpc-agent.exe --pair`, and verify every tab end-to-end over Wi-Fi.
2. **External / Worldwide Deployment**: Deploy `infra/docker-compose.yml` (`signaling-server` + `coturn`) on a public VM with DNS + TLS (`wss://`), then execute the cross-network matrix (mobile data, different Wi-Fi, TURN relay fallback, Wi-Fi <-> 4G/5G handoff).
3. **Production APK Signing**: Set `POCKETPC_KEYSTORE_PATH`, `POCKETPC_KEYSTORE_PASSWORD`, `POCKETPC_KEY_ALIAS`, and `POCKETPC_KEY_PASSWORD` before running `gradle assembleRelease`.
4. **System Audio Loopback**: On Windows laptops without a `Stereo Mix` DirectShow device, add a native WASAPI loopback (`IAudioCaptureClient`) backend or install a virtual loopback driver, and wire the Opus RTP track to WebRTC on Android.
