# PocketPC Final Validation & Test Results

All outputs recorded here are from actual commands run on `final-validation` (2026-12-24). Zero fabricated results.

## 1. Android APK Verification (`aapt2` & `apksigner`)
- **Debug APK (`app-debug.apk`):**
  - Package: `com.pocketpc.app`, `versionCode='2'`, `versionName='1.0.0'`
  - `minSdkVersion='26'`, `targetSdkVersion='35'`, `compileSdkVersion='35'`
  - Permissions: `INTERNET`, `ACCESS_NETWORK_STATE`, `CAMERA`, `com.pocketpc.app.DYNAMIC_RECEIVER_NOT_EXPORTED_PERMISSION`
  - Signer: `C=US, O=Android, CN=Android Debug` (SHA-256: `50180077c7c25573f86baca63744bb000aa585110c134e1d5ad907d239fcd4a1`)
- **Release APK (`app-release-unsigned.apk`):**
  - `apksigner verify`: **DOES NOT VERIFY (`ERROR: Missing META-INF/MANIFEST.MF`)** — expected because `POCKETPC_KEYSTORE_PATH` is unset (**BLOCKED**).

## 2. Security Audit Checks
- **Secret Scan** (`*.go`, `*.kt`, `*.kts`, `*.yml`, `*.conf`, `*.ps1`): **0 hardcoded private keys or static TURN secrets found.**
- **All 11 Go Test Packages** (`windows-agent` + `signaling-server`): **PASS** (verified against live Windows APIs).
- **Physical Penetration Test:** **NOT PERFORMED**.

## 3. Physical Device & Cross-Network Tests
- `adb devices`: **0 devices attached**.
- Same Wi-Fi / Different Wi-Fi / Mobile data / Direct P2P / `coturn` TURN relay / Network switching / Agent & Android restart reconnection: **BLOCKED / NOT TESTED** (no physical Android phone or public `coturn`/VPS endpoint available in this environment).
