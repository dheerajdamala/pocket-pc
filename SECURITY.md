# PocketPC Security Architecture & Threat Model

## 1. Security Principles

1. **Zero Implicit Trust**: Never trust LANs, signaling servers, or unauthenticated peers.
2. **Mutual Cryptographic Identity**: Both Windows Agent and Android Client authenticate using Ed25519 asymmetric keypairs. No static passwords or hardcoded secrets.
3. **End-to-End Transport Encryption**:
   - Signaling: TLS 1.2+ (`wss://`)
   - Media & DataChannels: WebRTC DTLS-SRTP with fingerprint verification in signed SDP
4. **Least Privilege & Explicit Authorization**:
   - Sensitive operations (PowerShell/CMD execution, process termination, power actions like shutdown/restart, accessing directories outside configured roots) require explicit authorization checks and audit logging.
   - The laptop owner can terminate any active remote session or revoke any paired device at any time.
5. **Defense in Depth**:
   - Rate limiting on signaling auth and pairing attempts.
   - Timestamp + nonce replay protection.
   - Input validation on all protocol messages and file paths (path traversal prevention).

## 2. Threat Model

| Threat | Mitigation |
| :--- | :--- |
| **Unauthorized Remote Access** | Device must complete QR-code pairing (120s TTL, single-use 256-bit secret) and be stored in the Windows Agent's local allowlist. All session offers require valid Ed25519 signatures from an allowlisted `device_id`. |
| **Compromised or Untrusted Signaling Server** | Signaling messages (`pair_request`, `session_offer`, `session_answer`) are signed by the peer's Ed25519 private key. WebRTC DTLS fingerprints are inside the signed SDP, preventing MITM on the media/data plane. |
| **Replay Attacks** | Every signed message includes a Unix timestamp (`±30s` window) and a 128-bit random `nonce` tracked in a bounded replay cache. |
| **Brute-Force / DoS on Signaling** | Per-IP and per-device token-bucket rate limiting on WebSocket connections, auth attempts, and message rates; strict max payload sizes. |
| **Path Traversal in File Manager** | Canonicalized path resolution (`filepath.Abs` + `filepath.Clean` + `EvalSymlinks` on existing ancestors + Windows case-insensitive prefix check + `FILE_ATTRIBUTE_REPARSE_POINT` junction/symlink escape guard) restricted to explicitly authorized root directories. |
| **Privilege Escalation / Unrestricted Shell** | Terminal access is gated behind authenticated, allowlisted WebRTC sessions (`session_id` checked on every RPC), with persistent non-elevated shells by default, session/output/rate limits, command audit logging, process-tree cleanup on disconnect, and owner kill-switch. Critical Windows system processes cannot be terminated remotely. |
| **Stolen Android Device** | Device can be revoked instantly from the Windows Agent (`--revoke <device_id>` or tray/UI), immediately severing active sessions and rejecting future offers. Session inactivity timeout auto-locks the client. |
| **TURN Credential Abuse** | `coturn` uses ephemeral HMAC-SHA1 REST credentials with a short TTL (1 hour), issued only to authenticated signaling peers. |

## 3. Audit Logging

The Windows Agent writes structured JSON audit logs for:
- Pairing attempts (success/failure/expired)
- Device revocation
- Incoming session offers (accepted/rejected + reason)
- Session start and termination
- Sensitive operations (terminal commands, file deletions, power actions)
