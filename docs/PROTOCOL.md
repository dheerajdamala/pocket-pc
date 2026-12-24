# PocketPC Communication Protocol (v1)

## 1. Cryptographic Identity & Pairing

### Device Identity
Every Windows Agent and Android Client generates a persistent **Ed25519** keypair on first launch:
- `device_id`: Base64URL(SHA-256(public_key)) (32 bytes, URL-safe identifier)
- `public_key`: Raw 32-byte Ed25519 public key (Base64 encoded in JSON)

### QR Code Pairing Flow
1. Windows Agent generates an ephemeral pairing session:
   - `pairing_id`: 16-byte random hex/Base64URL ID
   - `pairing_secret`: 32-byte random CSPRNG secret (valid for 120 seconds, single-use)
   - `agent_id`, `agent_name`, `agent_pub_key`, `signaling_url`, `expires_at`
2. Windows Agent displays a QR code containing the JSON payload `pocketpc://pair?...` (or JSON).
3. Android Client scans the QR code, extracts `agent_pub_key` and `pairing_secret`, and sends a `pair_request` to the Signaling Server (or directly if paired) signed with Android's Ed25519 private key and an HMAC-SHA256 proof using `pairing_secret`.
4. Windows Agent verifies the HMAC-SHA256 proof and Android's Ed25519 signature, prompts/confirms pairing (or auto-approves valid QR secret within TTL), stores `client_id` + `client_pub_key` in its allowlist, and responds with `pair_ack` signed by the Agent's Ed25519 key.
5. Both devices now hold each other's pinned public keys.

## 2. Signaling Protocol (WebSocket over TLS)

All messages are JSON envelopes:

```json
{
  "type": "string",
  "id": "uuid-v4",
  "from": "device_id",
  "to": "device_id",
  "timestamp": 1735000000,
  "nonce": "base64-16-bytes",
  "signature": "base64-ed25519-sig",
  "payload": {}
}
```

### Authentication & Replay Protection
1. Client/Agent connects to `wss://<signaling-host>/ws`.
2. Server immediately sends `auth_challenge` with a 32-byte random `challenge` and server timestamp.
3. Peer responds with `auth_response`:
   - `device_id`, `public_key`, `device_type` (`"agent"` | `"client"`), `timestamp`, `nonce`
   - `signature`: Ed25519 signature over `"pocketpc-auth-v1|" + challenge + "|" + device_id + "|" + timestamp + "|" + nonce`
4. Server verifies:
   - `device_id == Base64URL(SHA256(public_key))`
   - `|now - timestamp| <= 30s`
   - `nonce` has not been seen within the replay window
   - Ed25519 signature is valid
5. Server marks the WebSocket connection as authenticated for `device_id` and sends `auth_ok` (including ephemeral `ice_servers` with time-limited TURN credentials).

### Message Types
- `auth_challenge`, `auth_response`, `auth_ok`, `auth_error`
- `pair_request`, `pair_ack`, `pair_reject`
- `session_offer` (SDP offer + `session_id` + client Ed25519 signature)
- `session_answer` (SDP answer + `session_id` + agent Ed25519 signature)
- `session_reject` (`session_id` + `reason`)
- `ice_candidate` (`session_id` + `candidate` + `sdp_mid` + `sdp_m_line_index`)
- `session_terminate` (`session_id` + `reason`)
- `peer_status`
- `ping` / `pong`
- `error`

## 3. Mutual Authentication at the Agent Boundary

Even though the Signaling Server authenticates device identities, **the Windows Agent never trusts the Signaling Server blindly**:
- Every `pair_request`, `session_offer`, and control message is end-to-end signed by the Android Client's Ed25519 private key.
- The Windows Agent checks `from` against its local allowlist (`allowlist.json`), verifies the Ed25519 signature, checks timestamp freshness (`<= 30s`), and rejects replayed nonces.
- Revoked devices are immediately rejected even if they hold valid signaling connections.

## 4. Phase 2: WebRTC Remote Desktop & Input DataChannel (`control`)

### Signed Session Offer / Answer
`session_offer` payload:
```json
{
  "session_id": "uuid-v4",
  "sdp": "...",
  "sdp_type": "offer",
  "timestamp": 1735000000,
  "nonce": "base64-16-bytes",
  "signature": "base64-ed25519-sig"
}
```
Canonical signing string: `"pocketpc-session-v1|" + session_id + "|" + sdp_type + "|" + timestamp + "|" + nonce + "|" + sha256_hex(sdp)`.

### DataChannel `"control"` Messages
Ordered, reliable SCTP DataChannel established over DTLS:
- `mouse_move`: `{"type":"mouse_move","x":0.5,"y":0.5}` (normalized `0.0..1.0` coordinates)
- `mouse_button`: `{"type":"mouse_button","button":"left|right|middle","action":"down|up|click|double_click","x":0.5,"y":0.5}`
- `mouse_scroll`: `{"type":"mouse_scroll","dx":0,"dy":-120}`
- `key_event`: `{"type":"key_event","action":"down|up|press","vk":65,"modifiers":["ctrl"]}`
- `shortcut`: `{"type":"shortcut","combo":"ctrl+c|ctrl+v|ctrl+x|ctrl+z|alt+tab|win+d|ctrl+shift+esc"}`
- `quality_hint`: `{"type":"quality_hint","width":1920,"height":1080,"fps":30,"bitrate_kbps":4000}`
- `session_stats`: `{"type":"session_stats","capture_fps":30.0,"encode_fps":30.0,"width":1920,"height":1080,"codec":"H264","ice_type":"host"}`

## 5. Phase 3: Remote File Management DataChannel (`files`)

Ordered, reliable SCTP DataChannel named `"files"` over DTLS.

### Request / Response Envelope
Request:
```json
{
  "req_id": "uuid-v4",
  "session_id": "uuid-v4",
  "op": "list_directory",
  "params": {}
}
```
Response:
```json
{
  "req_id": "uuid-v4",
  "op": "list_directory",
  "ok": true,
  "error_code": "",
  "error": "",
  "data": {}
}
```

### Supported Operations
- `list_drives`: Enumerates Windows drives with label, type, total bytes, and free bytes.
- `list_directory`: `path`, `offset`, `limit`, `sort_by` (`name|size|date|type`), `sort_desc`, `show_hidden`.
- `search_files`: `root`, `query`, `show_hidden`, `max_results`.
- `create_directory`: `path`.
- `rename`: `path`, `new_name`.
- `copy`: `src`, `dst`, `overwrite`.
- `move`: `src`, `dst`, `overwrite`.
- `delete`: `path`, `confirm` (must be `true`).
- `upload_init`: `dir`, `filename`, `size`, `sha256`, `duplicate_policy` (`rename|overwrite|fail`). Returns `transfer_id`, `chunk_size`, `offset`.
- `upload_chunk`: `transfer_id`, `offset`, `data_b64`.
- `upload_complete`: `transfer_id`. Verifies SHA-256 and atomically commits file.
- `download_init`: `path`, `offset`. Returns `transfer_id`, `filename`, `size`, `sha256`, `chunk_size`, `offset`.
- `download_chunk`: `transfer_id`, `offset`, `length`. Returns `offset`, `data_b64`, `eof`.
- `download_complete`: `transfer_id`. Finalizes and cleans up download session.
- `transfer_cancel`: `transfer_id`. Aborts transfer and removes temporary upload staging file.
- `transfer_resume`: `transfer_id`. Returns current committed byte `offset` for resumption.
- `transfer_status`: `transfer_id`. Returns `bytes_transferred`, `total_bytes`, `state`, `sha256`.

## 6. Phase 4: Remote Terminal DataChannel (`terminal`)

Ordered, reliable SCTP DataChannel named `"terminal"` over DTLS. Uses the same `req_id` / `session_id` / `op` / `params` request-response envelope as `"files"`.

### Client -> Agent Operations
- `terminal_create`: `{ "shell": "powershell|cmd", "cwd": "...", "cols": 120, "rows": 30 }`. Returns `term_id`, `shell`, `cwd`, `status`.
- `terminal_input`: `{ "term_id": "...", "data": "..." }`. Writes command/input bytes to persistent stdin.
- `terminal_resize`: `{ "term_id": "...", "cols": 120, "rows": 30 }`. Updates terminal geometry metadata.
- `terminal_interrupt`: `{ "term_id": "..." }`. Interrupts active running command / child process safely.
- `terminal_close`: `{ "term_id": "..." }`. Closes session and cleans up process tree.
- `terminal_status`: `{ "term_id": "..." }` (optional). Returns active session state, `cwd`, `exit_code`, and uptime.

### Agent -> Client Push Event
- `terminal_output`: `{ "type": "terminal_output", "term_id": "...", "stream": "stdout|stderr|system", "data": "...", "seq": 1, "timestamp": 1735000000 }`.

## 7. Phase 4: Applications & Processes DataChannel (`apps`)

Ordered, reliable SCTP DataChannel named `"apps"` over DTLS. Uses the same `req_id` / `session_id` / `op` / `params` envelope.

### Supported Operations
- `process_list`: `{ "search": "...", "sort_by": "name|cpu|memory|pid", "sort_desc": true }`.
- `process_inspect`: `{ "pid": 1234 }`.
- `process_terminate`: `{ "pid": 1234, "confirm": true }`. Protected Windows system processes are rejected.
- `application_list`: `{ "running_only": false, "include_installed": true, "search": "..." }`.
- `application_launch`: `{ "target": "notepad.exe", "args": [] }`.
- `application_close`: `{ "pid": 1234, "confirm": true }`.
- `application_minimize`: `{ "pid": 1234 }`.
- `application_maximize`: `{ "pid": 1234 }`.
- `application_focus`: `{ "pid": 1234 }`.

## 8. Phases 5–6: System Monitoring, Power, Services & Clipboard DataChannel (`system`)

Ordered, reliable SCTP DataChannel named `"system"` over DTLS. Uses the same `req_id` / `session_id` / `op` / `params` envelope.

### Supported Operations
- `system_snapshot`: Returns CPU, RAM, GPUs, storage drives, network interfaces, battery, OS version, uptime, and logged-in user.
- `system_set_profile`: `{ "profile": "low_power|balanced|high_detail" }`.
- `service_list`: `{ "search": "..." }`.
- `service_control`: `{ "name": "...", "action": "start|stop|restart", "confirm": true }`. Critical Windows services are protected.
- `power_action`: `{ "action": "lock|sleep|hibernate|restart|shutdown|cancel_shutdown", "confirm": true, "delay_sec": 0 }`.
- `clipboard_set_enabled`: `{ "enabled": true|false }`. Disabled by default until owner grants permission.
- `clipboard_get`: Returns `{ "text", "hash", "changed" }`.
- `clipboard_set`: `{ "text": "..." }` (max 256 KiB, SHA-256 deduplicated to prevent sync loops).
