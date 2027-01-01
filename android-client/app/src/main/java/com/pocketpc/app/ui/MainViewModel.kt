package com.pocketpc.app.ui

import android.app.Application
import android.os.Build
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import com.pocketpc.app.apps.AppsRepository
import com.pocketpc.app.apps.AppsUiState
import com.pocketpc.app.crypto.DeviceIdentity
import com.pocketpc.app.crypto.IdentityManager
import com.pocketpc.app.files.ClipboardMode
import com.pocketpc.app.files.FileSortField
import com.pocketpc.app.files.FilesRepository
import com.pocketpc.app.files.FilesUiState
import com.pocketpc.app.pairing.PairingProtocol
import com.pocketpc.app.system.SystemRepository
import com.pocketpc.app.system.SystemUiState
import com.pocketpc.app.terminal.TerminalRepository
import com.pocketpc.app.terminal.TerminalUiState
import com.pocketpc.app.wol.WakeOnLan
import com.pocketpc.app.pairing.QRPayload
import com.pocketpc.app.signaling.ConnectionState
import com.pocketpc.app.signaling.SignalingClient
import com.pocketpc.app.webrtc.DesktopStats
import com.pocketpc.app.webrtc.WebRTCClient
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import org.json.JSONObject
import org.webrtc.EglBase
import org.webrtc.PeerConnection
import org.webrtc.VideoTrack
import java.util.UUID

enum class NavTab(val label: String) {
    DESKTOP("Desktop"),
    FILES("Files"),
    TERMINAL("Terminal"),
    APPLICATIONS("Apps"),
    SYSTEM("System"),
    SETTINGS("Settings")
}

data class PairedLaptop(
    val agentId: String,
    val name: String,
    val publicKey: String,
    val signalingUrl: String,
    val isOnline: Boolean = false,
    val lastConnection: String = "Never",
    val connectionQuality: String = "—",
    val batteryStatus: String = "—"
)

data class MainUiState(
    val selectedTab: NavTab = NavTab.DESKTOP,
    val deviceId: String = "",
    val pairedLaptops: List<PairedLaptop> = emptyList(),
    val pairedLaptop: PairedLaptop? = null,
    val signalingState: ConnectionState = ConnectionState.DISCONNECTED,
    val statusMessage: String? = null,
    val showPairDialog: Boolean = false,
    val videoTrack: VideoTrack? = null,
    val iceState: PeerConnection.IceConnectionState = PeerConnection.IceConnectionState.NEW,
    val dataChannelOpen: Boolean = false,
    val filesChannelOpen: Boolean = false,
    val terminalChannelOpen: Boolean = false,
    val appsChannelOpen: Boolean = false,
    val systemChannelOpen: Boolean = false,
    val desktopStats: DesktopStats? = null,
    val cameraDevices: List<String> = emptyList(),
    val videoSource: String = "desktop",
    val activeCamera: String = "",
    val cameraError: String? = null,
    val systemAudioEnabled: Boolean = false,
    val privacyMode: Boolean = false
)

class MainViewModel(application: Application) : AndroidViewModel(application) {
    private val prefs = application.getSharedPreferences("pocketpc_prefs", 0)
    private val identity: DeviceIdentity = loadOrCreateIdentity()
    private var pendingQr: QRPayload? = null
    private var activeSessionId: String? = null
    private var pendingStartStream = false
    private var pendingShareUri: android.net.Uri? = null
    private var userDisconnected = false
    private var lastNormX = 0.5
    private var lastNormY = 0.5

    private val _uiState = MutableStateFlow(run {
        val list = loadPairedLaptops()
        val activeId = prefs.getString("paired_active_id", null)
        val active = list.firstOrNull { it.agentId == activeId } ?: list.firstOrNull()
        MainUiState(
            deviceId = identity.deviceId,
            pairedLaptops = list,
            pairedLaptop = active
        )
    })
    val uiState: StateFlow<MainUiState> = _uiState.asStateFlow()

    private val signalingClient = SignalingClient(
        identity = identity,
        deviceName = "${Build.MANUFACTURER} ${Build.MODEL}".trim(),
        onEnvelope = ::handleEnvelope
    )

    private val webRTCClient = WebRTCClient(
        context = application,
        onLocalIceCandidate = { cand ->
            val laptop = _uiState.value.pairedLaptop ?: return@WebRTCClient
            val sid = activeSessionId ?: return@WebRTCClient
            val payload = JSONObject().apply {
                put("session_id", sid)
                put("candidate", cand.sdp)
                put("sdp_mid", cand.sdpMid ?: "")
                put("sdp_m_line_index", cand.sdpMLineIndex)
            }
            signalingClient.send(JSONObject().apply {
                put("type", "ice_candidate")
                put("to", laptop.agentId)
                put("payload", payload)
            })
        },
        onSessionClosed = { reason ->
            _uiState.update { it.copy(statusMessage = "WebRTC session closed: $reason") }
        }
    )

    val eglContext: EglBase.Context get() = webRTCClient.eglBase.eglBaseContext

    val filesRepo = FilesRepository(
        webRTCClient = webRTCClient,
        contentResolver = application.contentResolver,
        sessionIdProvider = { activeSessionId }
    )
    val filesState: StateFlow<FilesUiState> = filesRepo.state

    val terminalRepo = TerminalRepository(
        webRTCClient = webRTCClient,
        sessionIdProvider = { activeSessionId },
        scope = viewModelScope
    )
    val terminalState: StateFlow<TerminalUiState> = terminalRepo.state

    val appsRepo = AppsRepository(
        webRTCClient = webRTCClient,
        sessionIdProvider = { activeSessionId }
    )
    val appsState: StateFlow<AppsUiState> = appsRepo.state

    val systemRepo = SystemRepository(
        webRTCClient = webRTCClient,
        sessionIdProvider = { activeSessionId }
    )
    val systemState: StateFlow<SystemUiState> = systemRepo.state

    init {
        viewModelScope.launch {
            signalingClient.state.collect { st ->
                _uiState.update { it.copy(signalingState = st) }
                if (st == ConnectionState.AUTHENTICATED) {
                    val qr = pendingQr
                    if (qr != null) {
                        sendPairRequest(qr)
                    } else {
                        _uiState.value.pairedLaptop?.let { queryPeerStatus(it.agentId) }
                        if (pendingStartStream) {
                            pendingStartStream = false
                            startRemoteDesktop()
                        }
                    }
                } else if ((st == ConnectionState.ERROR || st == ConnectionState.DISCONNECTED) &&
                    !userDisconnected && _uiState.value.pairedLaptop != null
                ) {
                    kotlinx.coroutines.delay(3000)
                    if (!userDisconnected && signalingClient.state.value == ConnectionState.DISCONNECTED ||
                        !userDisconnected && signalingClient.state.value == ConnectionState.ERROR
                    ) {
                        _uiState.value.pairedLaptop?.let { signalingClient.connect(it.signalingUrl) }
                    }
                }
            }
        }
        // Auto-reconnect on launch to remembered laptop
        _uiState.value.pairedLaptop?.let { laptop ->
            signalingClient.connect(laptop.signalingUrl)
        }
        viewModelScope.launch {
            signalingClient.lastError.collect { err ->
                if (!err.isNullOrBlank()) {
                    _uiState.update { it.copy(statusMessage = "Connection error: $err") }
                }
            }
        }
        viewModelScope.launch {
            webRTCClient.remoteVideoTrack.collect { track ->
                _uiState.update { it.copy(videoTrack = track) }
            }
        }
        viewModelScope.launch {
            webRTCClient.iceState.collect { st ->
                _uiState.update { it.copy(iceState = st) }
            }
        }
        viewModelScope.launch {
            webRTCClient.dataChannelOpen.collect { open ->
                _uiState.update { it.copy(dataChannelOpen = open) }
            }
        }
        viewModelScope.launch {
            webRTCClient.filesChannelOpen.collect { open ->
                _uiState.update { it.copy(filesChannelOpen = open) }
                if (open) {
                    val uri = pendingShareUri
                    if (uri != null) {
                        pendingShareUri = null
                        _uiState.update { it.copy(statusMessage = "Uploading shared file to PC...") }
                        filesRepo.uploadUri(uri)
                    }
                }
            }
        }
        viewModelScope.launch {
            webRTCClient.terminalChannelOpen.collect { open ->
                _uiState.update { it.copy(terminalChannelOpen = open) }
            }
        }
        viewModelScope.launch {
            webRTCClient.appsChannelOpen.collect { open ->
                _uiState.update { it.copy(appsChannelOpen = open) }
            }
        }
        viewModelScope.launch {
            webRTCClient.systemChannelOpen.collect { open ->
                _uiState.update { it.copy(systemChannelOpen = open) }
            }
        }
        viewModelScope.launch {
            webRTCClient.stats.collect { st ->
                _uiState.update { it.copy(desktopStats = st) }
            }
        }
        viewModelScope.launch {
            webRTCClient.cameraDevices.collect { devs ->
                _uiState.update { it.copy(cameraDevices = devs) }
            }
        }
        viewModelScope.launch {
            webRTCClient.videoSource.collect { src ->
                _uiState.update { it.copy(videoSource = src) }
            }
        }
        viewModelScope.launch {
            webRTCClient.activeCamera.collect { cam ->
                _uiState.update { it.copy(activeCamera = cam) }
            }
        }
        viewModelScope.launch {
            webRTCClient.cameraError.collect { err ->
                _uiState.update { it.copy(cameraError = err) }
            }
        }
        viewModelScope.launch {
            webRTCClient.privacyMode.collect { enabled ->
                _uiState.update { it.copy(privacyMode = enabled) }
            }
        }
    }

    fun selectTab(tab: NavTab) {
        _uiState.update { it.copy(selectedTab = tab) }
    }

    fun setShowPairDialog(show: Boolean) {
        _uiState.update { it.copy(showPairDialog = show) }
    }

    fun pairWithQrJson(rawJson: String) {
        try {
            val qr = QRPayload.parse(rawJson.trim())
            pendingQr = qr
            _uiState.update {
                it.copy(
                    showPairDialog = false,
                    statusMessage = "Connecting to signaling to pair with ${qr.agentName}..."
                )
            }
            signalingClient.connect(qr.signalingUrl)
        } catch (e: Exception) {
            _uiState.update { it.copy(statusMessage = "Invalid QR payload: ${e.message}") }
        }
    }

    fun toggleConnect() {
        val laptop = _uiState.value.pairedLaptop ?: run {
            setShowPairDialog(true)
            return
        }
        if (_uiState.value.signalingState == ConnectionState.AUTHENTICATED ||
            _uiState.value.signalingState == ConnectionState.CONNECTING
        ) {
            userDisconnected = true
            pendingStartStream = false
            endRemoteDesktop()
            signalingClient.disconnect()
            _uiState.update {
                it.copy(
                    pairedLaptop = laptop.copy(isOnline = false, connectionQuality = "Disconnected"),
                    statusMessage = "Disconnected"
                )
            }
        } else {
            userDisconnected = false
            signalingClient.connect(laptop.signalingUrl)
        }
    }

    fun startRemoteDesktop() {
        val laptop = _uiState.value.pairedLaptop ?: run {
            setShowPairDialog(true)
            return
        }
        userDisconnected = false
        if (_uiState.value.signalingState != ConnectionState.AUTHENTICATED) {
            pendingStartStream = true
            signalingClient.connect(laptop.signalingUrl)
            _uiState.update { it.copy(statusMessage = "Connecting to laptop...") }
            return
        }
        val sid = UUID.randomUUID().toString()
        activeSessionId = sid
        _uiState.update { it.copy(statusMessage = "Starting live desktop stream...") }

        webRTCClient.startSession(
            iceServers = signalingClient.iceServers.value,
            onOfferReady = { desc ->
                val payload = signalingClient.buildSignedSessionPayload(sid, desc.description, "offer")
                signalingClient.send(JSONObject().apply {
                    put("type", "session_offer")
                    put("id", sid)
                    put("to", laptop.agentId)
                    put("payload", payload)
                })
            },
            onError = { err ->
                _uiState.update { it.copy(statusMessage = "WebRTC error: $err") }
            }
        )
    }

    fun endRemoteDesktop() {
        val laptop = _uiState.value.pairedLaptop
        val sid = activeSessionId
        if (laptop != null && sid != null) {
            signalingClient.send(JSONObject().apply {
                put("type", "session_terminate")
                put("to", laptop.agentId)
                put("payload", JSONObject().apply {
                    put("session_id", sid)
                    put("reason", "user_disconnect")
                })
            })
        }
        activeSessionId = null
        webRTCClient.closeSession()
    }

    fun sendMouseMove(x: Double, y: Double) {
        lastNormX = x
        lastNormY = y
        webRTCClient.sendControl(JSONObject().apply {
            put("type", "mouse_move")
            put("x", x)
            put("y", y)
        })
    }

    fun sendMouseButton(button: String, action: String, x: Double = lastNormX, y: Double = lastNormY) {
        lastNormX = x
        lastNormY = y
        webRTCClient.sendControl(JSONObject().apply {
            put("type", "mouse_button")
            put("button", button)
            put("action", action)
            put("x", x)
            put("y", y)
        })
    }

    fun sendMouseScroll(dx: Int, dy: Int) {
        webRTCClient.sendControl(JSONObject().apply {
            put("type", "mouse_scroll")
            put("dx", dx)
            put("dy", dy)
        })
    }

    fun sendKeyChar(ch: Char) {
        val vk = charToVirtualKey(ch) ?: return
        val modifiers = if (ch.isUpperCase()) listOf("shift") else emptyList()
        webRTCClient.sendControl(JSONObject().apply {
            put("type", "key_event")
            put("action", "press")
            put("vk", vk)
            if (modifiers.isNotEmpty()) put("modifiers", org.json.JSONArray(modifiers))
        })
    }

    fun sendKeyVK(vk: Int) {
        webRTCClient.sendControl(JSONObject().apply {
            put("type", "key_event")
            put("action", "press")
            put("vk", vk)
        })
    }

    fun sendShortcut(combo: String) {
        webRTCClient.sendControl(JSONObject().apply {
            put("type", "shortcut")
            put("combo", combo)
        })
    }

    fun selectMonitor(index: Int) {
        webRTCClient.sendControl(JSONObject().apply {
            put("type", "select_monitor")
            put("monitor", index)
        })
    }

    fun sendQualityHint(width: Int, height: Int, bitrateKbps: Int) {
        webRTCClient.sendControl(JSONObject().apply {
            put("type", "quality_hint")
            put("width", width)
            put("height", height)
            put("fps", 30)
            put("bitrate_kbps", bitrateKbps)
        })
    }

    fun requestCameraList() {
        webRTCClient.sendControl(JSONObject().apply {
            put("type", "list_cameras")
        })
    }

    fun setVideoSource(source: String, device: String = "") {
        webRTCClient.sendControl(JSONObject().apply {
            put("type", "set_video_source")
            put("source", source)
            if (device.isNotEmpty()) put("device", device)
        })
    }

    fun togglePrivacyMode() {
        val next = !_uiState.value.privacyMode
        webRTCClient.sendControl(JSONObject().apply {
            put("type", "set_privacy_mode")
            put("enabled", next)
        })
    }

    fun toggleSystemAudio() {
        val sessId = activeSessionId ?: return
        val next = !_uiState.value.systemAudioEnabled
        webRTCClient.setAudioMuted(!next)
        viewModelScope.launch {
            try {
                val resp = webRTCClient.sendSystemRequest(
                    sessionId = sessId,
                    op = "audio_set_enabled",
                    params = JSONObject().apply { put("enabled", next) }
                )
                val ok = resp.optBoolean("ok", false)
                if (ok) {
                    val data = resp.optJSONObject("data")
                    _uiState.update { it.copy(systemAudioEnabled = data?.optBoolean("enabled", next) ?: next) }
                } else {
                    _uiState.update { it.copy(systemAudioEnabled = false, statusMessage = resp.optString("error", "System audio failed")) }
                }
            } catch (e: Exception) {
                _uiState.update { it.copy(systemAudioEnabled = false, statusMessage = "System audio error: ${e.message}") }
            }
        }
    }

    fun getWolMac(): String = prefs.getString("wol_mac", "") ?: ""
    fun setWolMac(mac: String) {
        prefs.edit().putString("wol_mac", mac.trim()).apply()
    }

    fun sendWakeOnLan(mac: String) {
        val targetMac = mac.trim()
        if (targetMac.isEmpty()) {
            _uiState.update { it.copy(statusMessage = "Enter a MAC address in Settings first") }
            return
        }
        setWolMac(targetMac)
        viewModelScope.launch {
            val res = WakeOnLan.sendMagicPacket(targetMac)
            _uiState.update {
                it.copy(
                    statusMessage = if (res.isSuccess) {
                        "Wake-on-LAN magic packet sent to $targetMac"
                    } else {
                        "WoL failed: ${res.exceptionOrNull()?.message}"
                    }
                )
            }
        }
    }

    fun isBiometricEnabled(): Boolean = prefs.getBoolean("biometric_lock", false)
    fun setBiometricEnabled(enabled: Boolean) {
        prefs.edit().putBoolean("biometric_lock", enabled).apply()
    }

    fun updateSignalingUrl(newUrl: String) {
        val laptop = _uiState.value.pairedLaptop ?: return
        val trimmed = newUrl.trim()
        if (trimmed.isEmpty()) return
        val updated = laptop.copy(signalingUrl = trimmed)
        savePairedLaptop(updated)
        _uiState.update { it.copy(pairedLaptop = updated, statusMessage = "Updated signaling URL") }
        signalingClient.connect(trimmed)
    }

    fun selectLaptop(agentId: String) {
        val target = _uiState.value.pairedLaptops.firstOrNull { it.agentId == agentId } ?: return
        if (_uiState.value.pairedLaptop?.agentId == agentId) return
        userDisconnected = false
        pendingStartStream = false
        endRemoteDesktop()
        prefs.edit().putString("paired_active_id", agentId).apply()
        _uiState.update { it.copy(pairedLaptop = target, statusMessage = "Switching to ${target.name}...") }
        signalingClient.connect(target.signalingUrl)
    }

    fun forgetLaptop() {
        val removing = _uiState.value.pairedLaptop ?: return
        userDisconnected = true
        pendingStartStream = false
        endRemoteDesktop()
        signalingClient.disconnect()
        val remaining = _uiState.value.pairedLaptops.filterNot { it.agentId == removing.agentId }
        val nextActive = remaining.firstOrNull()
        savePairedLaptopsList(remaining, nextActive?.agentId)
        _uiState.update {
            it.copy(
                pairedLaptops = remaining,
                pairedLaptop = nextActive,
                statusMessage = "Removed ${removing.name}"
            )
        }
        nextActive?.let {
            userDisconnected = false
            signalingClient.connect(it.signalingUrl)
        }
    }

    fun filesLoadDrives() { viewModelScope.launch { filesRepo.loadDrives() } }
    fun filesRefresh() { viewModelScope.launch { filesRepo.refresh() } }
    fun filesOpenPath(path: String) { viewModelScope.launch { filesRepo.navigateTo(path) } }
    fun filesBack() { viewModelScope.launch { filesRepo.goBack() } }
    fun filesForward() { viewModelScope.launch { filesRepo.goForward() } }
    fun filesLoadMore() { viewModelScope.launch { filesRepo.loadMore() } }
    fun filesSearch(q: String) { viewModelScope.launch { filesRepo.search(q) } }
    fun filesSort(f: FileSortField) { viewModelScope.launch { filesRepo.setSort(f) } }
    fun filesToggleHidden() { viewModelScope.launch { filesRepo.toggleShowHidden() } }
    fun filesToggleSelect(p: String) = filesRepo.toggleSelection(p)
    fun filesClearSelect() = filesRepo.clearSelection()
    fun filesCopySelected(paths: List<String>, mode: ClipboardMode) = filesRepo.copyToClipboard(paths, mode)
    fun filesPaste() { viewModelScope.launch { filesRepo.pasteClipboard() } }
    fun filesCreateFolder(name: String) { viewModelScope.launch { filesRepo.createFolder(name) } }
    fun filesRename(path: String, newName: String) { viewModelScope.launch { filesRepo.renameEntry(path, newName) } }
    fun filesDelete(paths: List<String>) { viewModelScope.launch { filesRepo.deletePaths(paths) } }
    fun queueSharedFileUpload(uri: android.net.Uri) {
        if (_uiState.value.filesChannelOpen) {
            filesUploadUris(listOf(uri))
        } else {
            pendingShareUri = uri
            _uiState.update { it.copy(statusMessage = "Connecting to upload shared file...") }
            startRemoteDesktop()
        }
    }

    fun filesUploadUris(uris: List<android.net.Uri>) {
        viewModelScope.launch { uris.forEach { filesRepo.uploadUri(it) } }
    }
    fun filesDownloadToUri(remotePath: String, destUri: android.net.Uri) {
        viewModelScope.launch { filesRepo.downloadToUri(remotePath, destUri) }
    }
    fun filesCancelTransfer(id: String) = filesRepo.cancelTransfer(id)

    fun termCreateTab(shell: String) { viewModelScope.launch { terminalRepo.createTab(shell) } }
    fun termSelectTab(id: String) = terminalRepo.selectTab(id)
    fun termCloseTab(id: String) { viewModelScope.launch { terminalRepo.closeTab(id) } }
    fun termSendCommand(cmd: String, nl: Boolean) { viewModelScope.launch { terminalRepo.sendCommand(cmd, nl) } }
    fun termInterrupt() { viewModelScope.launch { terminalRepo.interruptActive() } }
    fun termClear() = terminalRepo.clearActiveOutput()
    fun termSetFontSize(sp: Float) = terminalRepo.setFontSize(sp)

    fun appsRefresh(includeInstalled: Boolean, search: String) { viewModelScope.launch { appsRepo.refreshApps(includeInstalled, search) } }
    fun appsRefreshProcesses(search: String, sortBy: String) { viewModelScope.launch { appsRepo.refreshProcesses(search, sortBy) } }
    fun appsLaunch(target: String) { viewModelScope.launch { appsRepo.launchApp(target) } }
    fun appsWindowAction(pid: Int, action: String) { viewModelScope.launch { appsRepo.windowAction(pid, action) } }
    fun appsTerminateProcess(pid: Int) { viewModelScope.launch { appsRepo.terminateProcess(pid) } }

    fun sysRefreshSnapshot() { viewModelScope.launch { systemRepo.refreshSnapshot() } }
    fun sysSetProfile(p: String) { viewModelScope.launch { systemRepo.setProfile(p) } }
    fun sysSetKeepAwake(enabled: Boolean) { viewModelScope.launch { systemRepo.setKeepAwake(enabled) } }
    fun sysRefreshServices(q: String) { viewModelScope.launch { systemRepo.refreshServices(q) } }
    fun sysControlService(name: String, action: String) { viewModelScope.launch { systemRepo.controlService(name, action) } }
    fun sysPowerAction(action: String) { viewModelScope.launch { systemRepo.powerAction(action) } }
    fun sysSetClipboardEnabled(enabled: Boolean) { viewModelScope.launch { systemRepo.setClipboardEnabled(enabled) } }
    fun sysPushClipboard(text: String) { viewModelScope.launch { systemRepo.pushClipboard(text) } }
    fun sysPullClipboard(onText: (String) -> Unit) { viewModelScope.launch { systemRepo.pullClipboard(onText) } }

    private fun charToVirtualKey(ch: Char): Int? {
        return when {
            ch in 'a'..'z' -> ch.uppercaseChar().code
            ch in 'A'..'Z' -> ch.code
            ch in '0'..'9' -> ch.code
            ch == ' ' -> 0x20
            ch == '\n' -> 0x0D
            ch == '.' -> 0xBE
            ch == ',' -> 0xBC
            ch == '-' -> 0xBD
            ch == '/' -> 0xBF
            else -> null
        }
    }

    private fun sendPairRequest(qr: QRPayload) {
        val reqPayload = PairingProtocol.buildPairRequest(
            qr = qr,
            identity = identity,
            deviceName = "${Build.MANUFACTURER} ${Build.MODEL}".trim()
        )
        signalingClient.send(JSONObject().apply {
            put("type", "pair_request")
            put("id", UUID.randomUUID().toString())
            put("to", qr.agentId)
            put("payload", reqPayload)
        })
    }

    private fun queryPeerStatus(agentId: String) {
        signalingClient.send(JSONObject().apply {
            put("type", "peer_status")
            put("id", UUID.randomUUID().toString())
            put("to", agentId)
        })
    }

    private fun handleEnvelope(env: JSONObject) {
        when (env.optString("type")) {
            "pair_ack" -> {
                val qr = pendingQr ?: return
                val ack = env.optJSONObject("payload") ?: return
                if (PairingProtocol.verifyPairAck(ack, qr.agentPubKey, qr.pairingId)) {
                    val laptop = PairedLaptop(
                        agentId = qr.agentId,
                        name = qr.agentName,
                        publicKey = qr.agentPubKey,
                        signalingUrl = qr.signalingUrl,
                        isOnline = true,
                        lastConnection = "Just now",
                        connectionQuality = "Signaling Ready"
                    )
                    savePairedLaptop(laptop)
                    pendingQr = null
                    val updatedList = _uiState.value.pairedLaptops
                        .filterNot { it.agentId == laptop.agentId } + laptop
                    _uiState.update {
                        it.copy(
                            pairedLaptops = updatedList,
                            pairedLaptop = laptop,
                            statusMessage = "Paired securely with ${laptop.name}"
                        )
                    }
                } else {
                    _uiState.update { it.copy(statusMessage = "Pair ACK signature verification failed!") }
                }
            }
            "pair_reject" -> {
                val reason = env.optJSONObject("payload")?.optString("reason") ?: "Rejected"
                pendingQr = null
                _uiState.update { it.copy(statusMessage = "Pairing rejected: $reason") }
            }
            "session_answer" -> {
                val laptop = _uiState.value.pairedLaptop ?: return
                val payload = env.optJSONObject("payload") ?: return
                if (!signalingClient.verifySignedSessionPayload(payload, laptop.publicKey)) {
                    _uiState.update { it.copy(statusMessage = "Invalid agent signature on session_answer!") }
                    webRTCClient.closeSession()
                    return
                }
                webRTCClient.setRemoteAnswer(payload.getString("sdp")) { err ->
                    _uiState.update { it.copy(statusMessage = err) }
                }
            }
            "session_reject" -> {
                val reason = env.optJSONObject("payload")?.optString("reason") ?: "Denied"
                webRTCClient.closeSession()
                _uiState.update { it.copy(statusMessage = "Session rejected: $reason") }
            }
            "ice_candidate" -> {
                val payload = env.optJSONObject("payload") ?: return
                if (payload.optString("session_id") != activeSessionId) return
                webRTCClient.addRemoteIceCandidate(
                    candidate = payload.getString("candidate"),
                    sdpMid = payload.optString("sdp_mid", ""),
                    sdpMLineIndex = payload.optInt("sdp_m_line_index", 0)
                )
            }
            "peer_status" -> {
                val payload = env.optJSONObject("payload") ?: return
                val online = payload.optBoolean("online", false)
                _uiState.update { state ->
                    state.copy(
                        pairedLaptop = state.pairedLaptop?.copy(
                            isOnline = online,
                            connectionQuality = if (online) "Signaling Ready" else "Agent Offline"
                        )
                    )
                }
            }
        }
    }

    private fun loadOrCreateIdentity(): DeviceIdentity {
        val id = prefs.getString("device_id", null)
        val pub = prefs.getString("pub_key", null)
        val priv = prefs.getString("priv_key", null)
        if (id != null && pub != null && priv != null) {
            return DeviceIdentity(id, pub, priv)
        }
        val created = IdentityManager.generateIdentity()
        prefs.edit()
            .putString("device_id", created.deviceId)
            .putString("pub_key", created.publicKeyB64)
            .putString("priv_key", created.privateKeyB64)
            .apply()
        return created
    }

    private fun savePairedLaptop(laptop: PairedLaptop) {
        val current = loadPairedLaptops().filterNot { it.agentId == laptop.agentId } + laptop
        savePairedLaptopsList(current, laptop.agentId)
    }

    private fun savePairedLaptopsList(list: List<PairedLaptop>, activeId: String?) {
        val arr = org.json.JSONArray()
        list.forEach { l ->
            arr.put(JSONObject().apply {
                put("agent_id", l.agentId)
                put("name", l.name)
                put("pub_key", l.publicKey)
                put("signaling_url", l.signalingUrl)
            })
        }
        prefs.edit()
            .putString("paired_laptops_json", arr.toString())
            .putString("paired_active_id", activeId)
            .apply()
    }

    private fun loadPairedLaptops(): List<PairedLaptop> {
        val json = prefs.getString("paired_laptops_json", null)
        if (!json.isNullOrBlank()) {
            return try {
                val arr = org.json.JSONArray(json)
                buildList {
                    for (i in 0 until arr.length()) {
                        val o = arr.getJSONObject(i)
                        add(
                            PairedLaptop(
                                agentId = o.getString("agent_id"),
                                name = o.optString("name", "Windows PC"),
                                publicKey = o.getString("pub_key"),
                                signalingUrl = o.getString("signaling_url")
                            )
                        )
                    }
                }
            } catch (_: Exception) {
                emptyList()
            }
        }
        // Migrate legacy single-laptop preference
        val id = prefs.getString("paired_agent_id", null) ?: return emptyList()
        val name = prefs.getString("paired_agent_name", "Windows PC") ?: "Windows PC"
        val pub = prefs.getString("paired_agent_pub", null) ?: return emptyList()
        val url = prefs.getString("paired_signaling_url", null) ?: return emptyList()
        val migrated = listOf(PairedLaptop(agentId = id, name = name, publicKey = pub, signalingUrl = url))
        savePairedLaptopsList(migrated, id)
        return migrated
    }

    override fun onCleared() {
        super.onCleared()
        webRTCClient.release()
        signalingClient.disconnect()
    }
}
