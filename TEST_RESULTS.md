# PocketPC Test Results

All test results recorded here are from actual command executions. No fabricated results.

## Full Regression Suite (2026-12-24)

### 1. `signaling-server` (`go test -v ./...` & `go build`)
- `internal/security`: **PASS** (`TestReplayCache`, `TestRateLimiter`)
- `internal/server`: **PASS** (`TestSignalingAuthAndRelay`, `TestSignalingRejectsInvalidSignature`)
- Binary: `signaling-server/signaling-server.exe` built cleanly.

### 2. `windows-agent` (`go test ./...` & `go build`)
- `internal/agent`: **PASS** (`0.093s`)
- `internal/apps`: **PASS** (`4.033s`, enumerated 459 live processes & 6 windowed apps)
- `internal/capture`: **PASS** (`0.841s`, DXGI Desktop Duplication 1920x1080)
- `internal/clipboard`: **PASS** (`0.058s`, permission gate & anti-loop deduplication)
- `internal/encoder`: **PASS** (`4.279s`, `h264_qsv` 720p & 1080p)
- `internal/files`: **PASS** (path traversal, symlink escape, CRUD, search, chunked SHA-256 upload/download/resume)
- `internal/input`: **PASS** (validation & rate limiter)
- `internal/monitoring`: **PASS** (`6.158s`, live host snapshot `Dheeraj`, `12th Gen Intel(R) Core(TM) i5-12500H`, 2 GPUs, battery, uptime, critical service & power guards)
- `internal/rtc`: **PASS** (`0.443s`, WebRTC ICE + DTLS + DataChannel)
- `internal/terminal`: **PASS** (`2.450s`, persistent PowerShell & CMD sessions)
- Binary: `windows-agent/pocketpc-agent.exe` built cleanly.

### 3. `android-client` (`gradle testDebugUnitTest assembleDebug --no-daemon`)
- **Result:** BUILD SUCCESSFUL (`49s`, 41 actionable tasks)
- `CryptoAndPairingTest` (5 unit tests): **PASS**
- Output APK: `android-client/app/build/outputs/apk/debug/app-debug.apk`

### 4. Explicitly NOT TESTED (Requires Physical Devices / External Infrastructure)
- Physical Android phone <-> Windows laptop end-to-end streaming, input, file transfer, terminal, apps, and monitoring over same Wi-Fi: **NOT TESTED**
- Different Wi-Fi / Android mobile data / NAT traversal / deployed `coturn` TURN relay fallback: **NOT TESTED**
- Network switching (Wi-Fi <-> 4G/5G) during active session: **NOT TESTED**
- Remote PC system audio streaming (WASAPI loopback): **NOT IMPLEMENTED**
