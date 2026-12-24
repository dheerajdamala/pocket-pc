package com.pocketpc.app.signaling

import com.pocketpc.app.crypto.DeviceIdentity
import com.pocketpc.app.crypto.IdentityManager
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import org.json.JSONObject
import java.nio.charset.StandardCharsets
import java.security.MessageDigest
import java.util.concurrent.TimeUnit

enum class ConnectionState {
    DISCONNECTED,
    CONNECTING,
    AUTHENTICATED,
    ERROR
}

data class ICEServerConfig(
    val urls: List<String>,
    val username: String = "",
    val credential: String = ""
)

class SignalingClient(
    private val identity: DeviceIdentity,
    private val deviceName: String,
    private val onEnvelope: (JSONObject) -> Unit
) {
    private val client = OkHttpClient.Builder()
        .pingInterval(25, TimeUnit.SECONDS)
        .readTimeout(0, TimeUnit.MILLISECONDS)
        .build()

    private var webSocket: WebSocket? = null

    private val _state = MutableStateFlow(ConnectionState.DISCONNECTED)
    val state: StateFlow<ConnectionState> = _state.asStateFlow()

    private val _iceServers = MutableStateFlow<List<ICEServerConfig>>(emptyList())
    val iceServers: StateFlow<List<ICEServerConfig>> = _iceServers.asStateFlow()

    private val _lastError = MutableStateFlow<String?>(null)
    val lastError: StateFlow<String?> = _lastError.asStateFlow()

    fun connect(url: String) {
        disconnect()
        _state.value = ConnectionState.CONNECTING
        _lastError.value = null

        val req = Request.Builder().url(url).build()
        webSocket = client.newWebSocket(req, object : WebSocketListener() {
            override fun onMessage(ws: WebSocket, text: String) {
                try {
                    val env = JSONObject(text)
                    when (env.optString("type")) {
                        "auth_challenge" -> handleAuthChallenge(ws, env.getJSONObject("payload"))
                        "auth_ok" -> {
                            parseIceServers(env.optJSONObject("payload"))
                            _state.value = ConnectionState.AUTHENTICATED
                        }
                        "auth_error" -> {
                            _lastError.value = env.optJSONObject("payload")?.optString("message") ?: "Auth failed"
                            _state.value = ConnectionState.ERROR
                        }
                        else -> onEnvelope(env)
                    }
                } catch (e: Exception) {
                    _lastError.value = e.message
                }
            }

            override fun onFailure(ws: WebSocket, t: Throwable, response: Response?) {
                _lastError.value = t.message ?: "Connection failed"
                _state.value = ConnectionState.ERROR
            }

            override fun onClosed(ws: WebSocket, code: Int, reason: String) {
                _state.value = ConnectionState.DISCONNECTED
            }
        })
    }

    private fun parseIceServers(payload: JSONObject?) {
        val arr = payload?.optJSONArray("ice_servers") ?: return
        val list = mutableListOf<ICEServerConfig>()
        for (i in 0 until arr.length()) {
            val obj = arr.optJSONObject(i) ?: continue
            val urlsArr = obj.optJSONArray("urls") ?: continue
            val urls = mutableListOf<String>()
            for (j in 0 until urlsArr.length()) {
                urls.add(urlsArr.getString(j))
            }
            if (urls.isNotEmpty()) {
                list.add(
                    ICEServerConfig(
                        urls = urls,
                        username = obj.optString("username", ""),
                        credential = obj.optString("credential", "")
                    )
                )
            }
        }
        _iceServers.value = list
    }

    private fun handleAuthChallenge(ws: WebSocket, payload: JSONObject) {
        val challenge = payload.getString("challenge")
        val ts = System.currentTimeMillis() / 1000L
        val nonce = IdentityManager.randomNonce()
        val signStr = "pocketpc-auth-v1|$challenge|${identity.deviceId}|$ts|$nonce"
        val sig = IdentityManager.sign(identity.privateKeyB64, signStr.toByteArray(StandardCharsets.UTF_8))

        val respPayload = JSONObject().apply {
            put("device_id", identity.deviceId)
            put("public_key", identity.publicKeyB64)
            put("device_type", "client")
            put("device_name", deviceName)
            put("challenge", challenge)
            put("timestamp", ts)
            put("nonce", nonce)
            put("signature", sig)
        }
        val env = JSONObject().apply {
            put("type", "auth_response")
            put("payload", respPayload)
        }
        ws.send(env.toString())
    }

    fun buildSignedSessionPayload(sessionId: String, sdp: String, sdpType: String): JSONObject {
        val ts = System.currentTimeMillis() / 1000L
        val nonce = IdentityManager.randomNonce()
        val sdpHashHex = MessageDigest.getInstance("SHA-256")
            .digest(sdp.toByteArray(StandardCharsets.UTF_8))
            .joinToString("") { "%02x".format(it) }
        val canonical = "pocketpc-session-v1|$sessionId|$sdpType|$ts|$nonce|$sdpHashHex"
        val sig = IdentityManager.sign(identity.privateKeyB64, canonical.toByteArray(StandardCharsets.UTF_8))

        return JSONObject().apply {
            put("session_id", sessionId)
            put("sdp", sdp)
            put("sdp_type", sdpType)
            put("timestamp", ts)
            put("nonce", nonce)
            put("signature", sig)
        }
    }

    fun verifySignedSessionPayload(payload: JSONObject, expectedAgentPubKey: String): Boolean {
        val sessionId = payload.optString("session_id")
        val sdp = payload.optString("sdp")
        val sdpType = payload.optString("sdp_type")
        val ts = payload.optLong("timestamp", 0L)
        val nonce = payload.optString("nonce")
        val sig = payload.optString("signature")
        if (sessionId.isEmpty() || sdp.isEmpty() || sig.isEmpty()) return false

        val sdpHashHex = MessageDigest.getInstance("SHA-256")
            .digest(sdp.toByteArray(StandardCharsets.UTF_8))
            .joinToString("") { "%02x".format(it) }
        val canonical = "pocketpc-session-v1|$sessionId|$sdpType|$ts|$nonce|$sdpHashHex"
        return IdentityManager.verify(expectedAgentPubKey, canonical.toByteArray(StandardCharsets.UTF_8), sig)
    }

    fun send(envelope: JSONObject): Boolean {
        return webSocket?.send(envelope.toString()) ?: false
    }

    fun disconnect() {
        webSocket?.close(1000, "client_disconnect")
        webSocket = null
        _state.value = ConnectionState.DISCONNECTED
    }
}
