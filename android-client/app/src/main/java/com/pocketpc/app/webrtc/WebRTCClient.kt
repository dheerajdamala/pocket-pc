package com.pocketpc.app.webrtc

import android.content.Context
import com.pocketpc.app.signaling.ICEServerConfig
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.withTimeout
import org.json.JSONObject
import org.webrtc.*
import java.nio.ByteBuffer
import java.nio.charset.StandardCharsets
import java.util.UUID
import java.util.concurrent.ConcurrentHashMap

data class DesktopStats(
    val captureFps: Double = 0.0,
    val encodeFps: Double = 0.0,
    val width: Int = 0,
    val height: Int = 0,
    val codec: String = "H264",
    val iceType: String = "unknown",
    val monitorCount: Int = 1,
    val monitorIndex: Int = 0,
    val videoSource: String = "desktop"
)

class WebRTCClient(
    context: Context,
    private val onLocalIceCandidate: (IceCandidate) -> Unit,
    private val onSessionClosed: (String) -> Unit
) {
    val eglBase: EglBase = EglBase.create()
    private val factory: PeerConnectionFactory

    private var peerConnection: PeerConnection? = null
    private var controlChannel: DataChannel? = null
    private var filesChannel: DataChannel? = null
    private var termChannel: DataChannel? = null
    private var appsChannel: DataChannel? = null
    private var systemChannel: DataChannel? = null
    private val pendingFileRequests = ConcurrentHashMap<String, CompletableDeferred<JSONObject>>()
    private val pendingTermRequests = ConcurrentHashMap<String, CompletableDeferred<JSONObject>>()
    private val pendingAppsRequests = ConcurrentHashMap<String, CompletableDeferred<JSONObject>>()
    private val pendingSystemRequests = ConcurrentHashMap<String, CompletableDeferred<JSONObject>>()

    private val _remoteVideoTrack = MutableStateFlow<VideoTrack?>(null)
    val remoteVideoTrack: StateFlow<VideoTrack?> = _remoteVideoTrack.asStateFlow()

    private val _remoteAudioTrack = MutableStateFlow<AudioTrack?>(null)
    val remoteAudioTrack: StateFlow<AudioTrack?> = _remoteAudioTrack.asStateFlow()

    private val _iceState = MutableStateFlow(PeerConnection.IceConnectionState.NEW)
    val iceState: StateFlow<PeerConnection.IceConnectionState> = _iceState.asStateFlow()

    private val _dataChannelOpen = MutableStateFlow(false)
    val dataChannelOpen: StateFlow<Boolean> = _dataChannelOpen.asStateFlow()

    private val _filesChannelOpen = MutableStateFlow(false)
    val filesChannelOpen: StateFlow<Boolean> = _filesChannelOpen.asStateFlow()

    private val _terminalChannelOpen = MutableStateFlow(false)
    val terminalChannelOpen: StateFlow<Boolean> = _terminalChannelOpen.asStateFlow()

    private val _appsChannelOpen = MutableStateFlow(false)
    val appsChannelOpen: StateFlow<Boolean> = _appsChannelOpen.asStateFlow()

    private val _systemChannelOpen = MutableStateFlow(false)
    val systemChannelOpen: StateFlow<Boolean> = _systemChannelOpen.asStateFlow()

    private val _terminalOutput = MutableSharedFlow<JSONObject>(extraBufferCapacity = 128)
    val terminalOutput: SharedFlow<JSONObject> = _terminalOutput.asSharedFlow()

    private val _stats = MutableStateFlow<DesktopStats?>(null)
    val stats: StateFlow<DesktopStats?> = _stats.asStateFlow()

    private val _cameraDevices = MutableStateFlow<List<String>>(emptyList())
    val cameraDevices: StateFlow<List<String>> = _cameraDevices.asStateFlow()

    private val _videoSource = MutableStateFlow("desktop")
    val videoSource: StateFlow<String> = _videoSource.asStateFlow()

    private val _activeCamera = MutableStateFlow("")
    val activeCamera: StateFlow<String> = _activeCamera.asStateFlow()

    private val _cameraError = MutableStateFlow<String?>(null)
    val cameraError: StateFlow<String?> = _cameraError.asStateFlow()

    private val _privacyMode = MutableStateFlow(false)
    val privacyMode: StateFlow<Boolean> = _privacyMode.asStateFlow()

    init {
        PeerConnectionFactory.initialize(
            PeerConnectionFactory.InitializationOptions.builder(context.applicationContext)
                .createInitializationOptions()
        )
        val decoderFactory = DefaultVideoDecoderFactory(eglBase.eglBaseContext)
        val encoderFactory = DefaultVideoEncoderFactory(eglBase.eglBaseContext, true, true)
        factory = PeerConnectionFactory.builder()
            .setVideoDecoderFactory(decoderFactory)
            .setVideoEncoderFactory(encoderFactory)
            .createPeerConnectionFactory()
    }

    fun startSession(
        iceServers: List<ICEServerConfig>,
        onOfferReady: (SessionDescription) -> Unit,
        onError: (String) -> Unit
    ) {
        closeSession()

        val rtcServers = iceServers.map { cfg ->
            val builder = PeerConnection.IceServer.builder(cfg.urls)
            if (cfg.username.isNotEmpty()) builder.setUsername(cfg.username)
            if (cfg.credential.isNotEmpty()) builder.setPassword(cfg.credential)
            builder.createIceServer()
        }.ifEmpty {
            listOf(PeerConnection.IceServer.builder("stun:stun.l.google.com:19302").createIceServer())
        }

        val rtcConfig = PeerConnection.RTCConfiguration(rtcServers).apply {
            sdpSemantics = PeerConnection.SdpSemantics.UNIFIED_PLAN
            continualGatheringPolicy = PeerConnection.ContinualGatheringPolicy.GATHER_CONTINUALLY
        }

        val pc = factory.createPeerConnection(rtcConfig, object : PeerConnection.Observer {
            override fun onIceCandidate(candidate: IceCandidate) {
                onLocalIceCandidate(candidate)
            }

            override fun onIceConnectionChange(newState: PeerConnection.IceConnectionState) {
                _iceState.value = newState
                if (newState == PeerConnection.IceConnectionState.FAILED ||
                    newState == PeerConnection.IceConnectionState.CLOSED
                ) {
                    onSessionClosed(newState.name)
                }
            }

            override fun onTrack(transceiver: RtpTransceiver) {
                val track = transceiver.receiver.track()
                if (track is VideoTrack) {
                    _remoteVideoTrack.value = track
                } else if (track is AudioTrack) {
                    track.setEnabled(true)
                    _remoteAudioTrack.value = track
                }
            }

            override fun onAddStream(stream: MediaStream) {
                stream.videoTracks.firstOrNull()?.let { _remoteVideoTrack.value = it }
                stream.audioTracks.firstOrNull()?.let {
                    it.setEnabled(true)
                    _remoteAudioTrack.value = it
                }
            }

            override fun onSignalingChange(s: PeerConnection.SignalingState) {}
            override fun onIceConnectionReceivingChange(b: Boolean) {}
            override fun onIceGatheringChange(s: PeerConnection.IceGatheringState) {}
            override fun onIceCandidatesRemoved(c: Array<out IceCandidate>) {}
            override fun onRemoveStream(s: MediaStream) {}
            override fun onDataChannel(dc: DataChannel) {}
            override fun onRenegotiationNeeded() {}
        })

        if (pc == null) {
            onError("Failed to create PeerConnection")
            return
        }
        peerConnection = pc

        // Receive-only video transceiver for desktop/camera stream
        pc.addTransceiver(
            MediaStreamTrack.MediaType.MEDIA_TYPE_VIDEO,
            RtpTransceiver.RtpTransceiverInit(RtpTransceiver.RtpTransceiverDirection.RECV_ONLY)
        )

        // Receive-only audio transceiver for WASAPI loopback system audio (Opus)
        pc.addTransceiver(
            MediaStreamTrack.MediaType.MEDIA_TYPE_AUDIO,
            RtpTransceiver.RtpTransceiverInit(RtpTransceiver.RtpTransceiverDirection.RECV_ONLY)
        )

        // Ordered control DataChannel
        val dcInit = DataChannel.Init().apply { ordered = true }
        val dc = pc.createDataChannel("control", dcInit)
        controlChannel = dc
        dc.registerObserver(object : DataChannel.Observer {
            override fun onBufferedAmountChange(p0: Long) {}
            override fun onStateChange() {
                _dataChannelOpen.value = dc.state() == DataChannel.State.OPEN
            }
            override fun onMessage(buffer: DataChannel.Buffer) {
                if (buffer.binary) return
                val bytes = ByteArray(buffer.data.remaining())
                buffer.data.get(bytes)
                val text = String(bytes, StandardCharsets.UTF_8)
                try {
                    val obj = JSONObject(text)
                    when (obj.optString("type")) {
                        "session_stats" -> {
                            val src = obj.optString("video_source", "desktop")
                            val priv = obj.optBoolean("privacy_mode", _privacyMode.value)
                            _stats.value = DesktopStats(
                                captureFps = obj.optDouble("capture_fps", 0.0),
                                encodeFps = obj.optDouble("encode_fps", 0.0),
                                width = obj.optInt("width", 0),
                                height = obj.optInt("height", 0),
                                codec = obj.optString("codec", "H264"),
                                iceType = obj.optString("ice_type", "unknown"),
                                monitorCount = obj.optInt("monitor_count", 1),
                                monitorIndex = obj.optInt("monitor_index", 0),
                                videoSource = src
                            )
                            _videoSource.value = src
                            _privacyMode.value = priv
                        }
                        "privacy_mode_changed" -> {
                            _privacyMode.value = obj.optBoolean("enabled", false)
                        }
                        "cameras_list" -> {
                            val arr = obj.optJSONArray("devices")
                            val list = mutableListOf<String>()
                            if (arr != null) {
                                for (i in 0 until arr.length()) {
                                    val name = arr.optString(i)
                                    if (name.isNotEmpty()) list.add(name)
                                }
                            }
                            _cameraDevices.value = list
                            _videoSource.value = obj.optString("active_source", _videoSource.value)
                            _activeCamera.value = obj.optString("active_camera", _activeCamera.value)
                            if (list.isEmpty()) {
                                _cameraError.value = "No Windows webcam found"
                            } else {
                                _cameraError.value = null
                            }
                        }
                        "video_source_changed" -> {
                            _videoSource.value = obj.optString("active_source", "desktop")
                            _activeCamera.value = obj.optString("active_camera", "")
                            _cameraError.value = null
                        }
                        "camera_error" -> {
                            _videoSource.value = obj.optString("active_source", "desktop")
                            _cameraError.value = obj.optString("error", "Failed to start webcam")
                        }
                    }
                } catch (_: Exception) {}
            }
        })

        // Ordered files DataChannel
        val fdc = pc.createDataChannel("files", DataChannel.Init().apply { ordered = true })
        filesChannel = fdc
        fdc.registerObserver(object : DataChannel.Observer {
            override fun onBufferedAmountChange(p0: Long) {}
            override fun onStateChange() {
                _filesChannelOpen.value = fdc.state() == DataChannel.State.OPEN
            }
            override fun onMessage(buffer: DataChannel.Buffer) {
                if (buffer.binary) return
                val bytes = ByteArray(buffer.data.remaining())
                buffer.data.get(bytes)
                val text = String(bytes, StandardCharsets.UTF_8)
                try {
                    val obj = JSONObject(text)
                    val reqId = obj.optString("req_id")
                    if (reqId.isNotEmpty()) {
                        pendingFileRequests.remove(reqId)?.complete(obj)
                    }
                } catch (_: Exception) {}
            }
        })

        // Ordered terminal DataChannel
        val tdc = pc.createDataChannel("terminal", DataChannel.Init().apply { ordered = true })
        termChannel = tdc
        tdc.registerObserver(object : DataChannel.Observer {
            override fun onBufferedAmountChange(p0: Long) {}
            override fun onStateChange() {
                _terminalChannelOpen.value = tdc.state() == DataChannel.State.OPEN
            }
            override fun onMessage(buffer: DataChannel.Buffer) {
                if (buffer.binary) return
                val bytes = ByteArray(buffer.data.remaining())
                buffer.data.get(bytes)
                val text = String(bytes, StandardCharsets.UTF_8)
                try {
                    val obj = JSONObject(text)
                    if (obj.optString("type") == "terminal_output") {
                        _terminalOutput.tryEmit(obj)
                    } else {
                        val reqId = obj.optString("req_id")
                        if (reqId.isNotEmpty()) {
                            pendingTermRequests.remove(reqId)?.complete(obj)
                        }
                    }
                } catch (_: Exception) {}
            }
        })

        // Ordered apps DataChannel
        val adc = pc.createDataChannel("apps", DataChannel.Init().apply { ordered = true })
        appsChannel = adc
        adc.registerObserver(object : DataChannel.Observer {
            override fun onBufferedAmountChange(p0: Long) {}
            override fun onStateChange() {
                _appsChannelOpen.value = adc.state() == DataChannel.State.OPEN
            }
            override fun onMessage(buffer: DataChannel.Buffer) {
                if (buffer.binary) return
                val bytes = ByteArray(buffer.data.remaining())
                buffer.data.get(bytes)
                val text = String(bytes, StandardCharsets.UTF_8)
                try {
                    val obj = JSONObject(text)
                    val reqId = obj.optString("req_id")
                    if (reqId.isNotEmpty()) {
                        pendingAppsRequests.remove(reqId)?.complete(obj)
                    }
                } catch (_: Exception) {}
            }
        })

        // Ordered system DataChannel (monitoring, services, power, clipboard)
        val sdc = pc.createDataChannel("system", DataChannel.Init().apply { ordered = true })
        systemChannel = sdc
        sdc.registerObserver(object : DataChannel.Observer {
            override fun onBufferedAmountChange(p0: Long) {}
            override fun onStateChange() {
                _systemChannelOpen.value = sdc.state() == DataChannel.State.OPEN
            }
            override fun onMessage(buffer: DataChannel.Buffer) {
                if (buffer.binary) return
                val bytes = ByteArray(buffer.data.remaining())
                buffer.data.get(bytes)
                val text = String(bytes, StandardCharsets.UTF_8)
                try {
                    val obj = JSONObject(text)
                    val reqId = obj.optString("req_id")
                    if (reqId.isNotEmpty()) {
                        pendingSystemRequests.remove(reqId)?.complete(obj)
                    }
                } catch (_: Exception) {}
            }
        })

        pc.createOffer(object : SdpObserver {
            override fun onCreateSuccess(desc: SessionDescription) {
                pc.setLocalDescription(object : SdpObserver {
                    override fun onSetSuccess() { onOfferReady(desc) }
                    override fun onSetFailure(err: String) { onError("setLocalDescription: $err") }
                    override fun onCreateSuccess(p0: SessionDescription?) {}
                    override fun onCreateFailure(p0: String?) {}
                }, desc)
            }
            override fun onCreateFailure(err: String) { onError("createOffer: $err") }
            override fun onSetSuccess() {}
            override fun onSetFailure(p0: String?) {}
        }, MediaConstraints())
    }

    fun setRemoteAnswer(sdp: String, onError: (String) -> Unit) {
        val pc = peerConnection ?: return
        val desc = SessionDescription(SessionDescription.Type.ANSWER, sdp)
        pc.setRemoteDescription(object : SdpObserver {
            override fun onSetSuccess() {}
            override fun onSetFailure(err: String) { onError("setRemoteDescription: $err") }
            override fun onCreateSuccess(p0: SessionDescription?) {}
            override fun onCreateFailure(p0: String?) {}
        }, desc)
    }

    fun addRemoteIceCandidate(candidate: String, sdpMid: String, sdpMLineIndex: Int) {
        peerConnection?.addIceCandidate(IceCandidate(sdpMid, sdpMLineIndex, candidate))
    }

    fun sendControl(json: JSONObject): Boolean {
        val dc = controlChannel ?: return false
        if (dc.state() != DataChannel.State.OPEN) return false
        val data = ByteBuffer.wrap(json.toString().toByteArray(StandardCharsets.UTF_8))
        return dc.send(DataChannel.Buffer(data, false))
    }

    suspend fun sendFileRequest(
        sessionId: String,
        op: String,
        params: JSONObject = JSONObject(),
        timeoutMs: Long = 30_000L
    ): JSONObject {
        val fdc = filesChannel ?: throw IllegalStateException("Files channel not initialized")
        if (fdc.state() != DataChannel.State.OPEN) {
            throw IllegalStateException("Files channel not open")
        }
        val reqId = UUID.randomUUID().toString()
        val deferred = CompletableDeferred<JSONObject>()
        pendingFileRequests[reqId] = deferred

        val req = JSONObject().apply {
            put("req_id", reqId)
            put("session_id", sessionId)
            put("op", op)
            put("params", params)
        }
        val raw = req.toString().toByteArray(StandardCharsets.UTF_8)
        while (fdc.bufferedAmount() > 1024 * 1024) {
            kotlinx.coroutines.delay(5)
        }
        if (!fdc.send(DataChannel.Buffer(ByteBuffer.wrap(raw), false))) {
            pendingFileRequests.remove(reqId)
            throw IllegalStateException("Failed to send file request")
        }
        return withTimeout(timeoutMs) { deferred.await() }
    }

    suspend fun sendTerminalRequest(
        sessionId: String,
        op: String,
        params: JSONObject = JSONObject(),
        timeoutMs: Long = 20_000L
    ): JSONObject = sendRpcRequest(termChannel, pendingTermRequests, sessionId, op, params, timeoutMs)

    suspend fun sendAppsRequest(
        sessionId: String,
        op: String,
        params: JSONObject = JSONObject(),
        timeoutMs: Long = 25_000L
    ): JSONObject = sendRpcRequest(appsChannel, pendingAppsRequests, sessionId, op, params, timeoutMs)

    suspend fun sendSystemRequest(
        sessionId: String,
        op: String,
        params: JSONObject = JSONObject(),
        timeoutMs: Long = 20_000L
    ): JSONObject = sendRpcRequest(systemChannel, pendingSystemRequests, sessionId, op, params, timeoutMs)

    private suspend fun sendRpcRequest(
        dc: DataChannel?,
        pending: ConcurrentHashMap<String, CompletableDeferred<JSONObject>>,
        sessionId: String,
        op: String,
        params: JSONObject,
        timeoutMs: Long
    ): JSONObject {
        val channel = dc ?: throw IllegalStateException("Channel not initialized")
        if (channel.state() != DataChannel.State.OPEN) {
            throw IllegalStateException("Channel not open")
        }
        val reqId = UUID.randomUUID().toString()
        val deferred = CompletableDeferred<JSONObject>()
        pending[reqId] = deferred

        val req = JSONObject().apply {
            put("req_id", reqId)
            put("session_id", sessionId)
            put("op", op)
            put("params", params)
        }
        val raw = req.toString().toByteArray(StandardCharsets.UTF_8)
        if (!channel.send(DataChannel.Buffer(ByteBuffer.wrap(raw), false))) {
            pending.remove(reqId)
            throw IllegalStateException("Failed to send RPC request")
        }
        return withTimeout(timeoutMs) { deferred.await() }
    }

    fun setAudioMuted(muted: Boolean) {
        _remoteAudioTrack.value?.setEnabled(!muted)
    }

    fun setAudioVolume(volume: Double) {
        _remoteAudioTrack.value?.setVolume(volume.coerceIn(0.0, 1.0))
    }

    fun closeSession() {
        _remoteVideoTrack.value = null
        _remoteAudioTrack.value = null
        _dataChannelOpen.value = false
        _filesChannelOpen.value = false
        _terminalChannelOpen.value = false
        _appsChannelOpen.value = false
        _systemChannelOpen.value = false
        _stats.value = null
        _videoSource.value = "desktop"
        _activeCamera.value = ""
        _cameraError.value = null
        _privacyMode.value = false
        _iceState.value = PeerConnection.IceConnectionState.CLOSED
        pendingFileRequests.values.forEach { it.cancel() }
        pendingFileRequests.clear()
        pendingTermRequests.values.forEach { it.cancel() }
        pendingTermRequests.clear()
        pendingAppsRequests.values.forEach { it.cancel() }
        pendingAppsRequests.clear()
        pendingSystemRequests.values.forEach { it.cancel() }
        pendingSystemRequests.clear()
        try {
            systemChannel?.close()
            appsChannel?.close()
            termChannel?.close()
            filesChannel?.close()
            controlChannel?.close()
            peerConnection?.close()
        } catch (_: Exception) {}
        systemChannel = null
        appsChannel = null
        termChannel = null
        filesChannel = null
        controlChannel = null
        peerConnection = null
    }

    fun release() {
        closeSession()
        factory.dispose()
        eglBase.release()
    }
}
