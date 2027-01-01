package com.pocketpc.app.ui

import android.app.Activity
import android.content.pm.ActivityInfo
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.calculatePan
import androidx.compose.foundation.gestures.calculateZoom
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.KeyboardReturn
import androidx.compose.material.icons.filled.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.core.view.WindowCompat
import androidx.core.view.WindowInsetsCompat
import androidx.core.view.WindowInsetsControllerCompat
import com.pocketpc.app.webrtc.DesktopStats
import org.webrtc.EglBase
import org.webrtc.PeerConnection
import org.webrtc.RendererCommon
import org.webrtc.SurfaceViewRenderer
import org.webrtc.VideoTrack

@Composable
fun DesktopScreen(
    eglContext: EglBase.Context,
    videoTrack: VideoTrack?,
    iceState: PeerConnection.IceConnectionState,
    dataChannelOpen: Boolean,
    stats: DesktopStats?,
    isConnected: Boolean,
    onStartSession: () -> Unit,
    onDisconnect: () -> Unit,
    onMouseMove: (Double, Double) -> Unit,
    onMouseButton: (String, String, Double, Double) -> Unit,
    onMouseScroll: (Int, Int) -> Unit,
    onKeyChar: (Char) -> Unit,
    onKeyVK: (Int) -> Unit,
    onShortcut: (String) -> Unit,
    onSelectMonitor: (Int) -> Unit = {},
    onSelectQuality: (Int, Int, Int) -> Unit = { _, _, _ -> },
    videoSource: String = "desktop",
    cameraDevices: List<String> = emptyList(),
    cameraError: String? = null,
    onListCameras: () -> Unit = {},
    onSetVideoSource: (String, String) -> Unit = { _, _ -> },
    systemAudioEnabled: Boolean = false,
    onToggleAudio: () -> Unit = {},
    privacyMode: Boolean = false,
    onTogglePrivacy: () -> Unit = {},
    onToggleNav: () -> Unit = {}
) {
    val context = LocalContext.current
    val view = LocalView.current
    val haptics = LocalHapticFeedback.current
    var isLandscape by remember { mutableStateOf(false) }
    var showKeyboardBar by remember { mutableStateOf(false) }
    var showShortcuts by remember { mutableStateOf(false) }
    var showCameraMenu by remember { mutableStateOf(false) }
    var trackpadMode by remember { mutableStateOf(false) } // Direct Touch by default
    var dragMode by remember { mutableStateOf(false) } // Dedicated drag-to-select / drag-window mode
    val isCameraMode = videoSource == "camera"
    var keyInputText by remember { mutableStateOf("") }

    var actualVideoW by remember { mutableIntStateOf(1920) }
    var actualVideoH by remember { mutableIntStateOf(1080) }
    var videoBoxSize by remember { mutableStateOf(IntSize.Zero) }
    var lastTapX by remember { mutableDoubleStateOf(0.5) }
    var lastTapY by remember { mutableDoubleStateOf(0.5) }

    val videoW = (if (actualVideoW > 0) actualVideoW else stats?.width ?: 1920).coerceAtLeast(1)
    val videoH = (if (actualVideoH > 0) actualVideoH else stats?.height ?: 1080).coerceAtLeast(1)
    val videoAspect = videoW.toFloat() / videoH.toFloat()

    // Keep phone screen awake & apply true immersive fullscreen when landscape
    DisposableEffect(videoTrack, isLandscape) {
        view.keepScreenOn = videoTrack != null
        val activity = context as? Activity
        val window = activity?.window
        if (window != null) {
            val controller = WindowCompat.getInsetsController(window, view)
            controller.systemBarsBehavior = WindowInsetsControllerCompat.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE
            if (isLandscape && videoTrack != null) {
                controller.hide(WindowInsetsCompat.Type.systemBars())
            } else {
                controller.show(WindowInsetsCompat.Type.systemBars())
            }
        }
        onDispose {
            view.keepScreenOn = false
            val w = (context as? Activity)?.window
            if (w != null) {
                WindowCompat.getInsetsController(w, view).show(WindowInsetsCompat.Type.systemBars())
            }
        }
    }

    Box(
        modifier = Modifier
            .fillMaxSize()
            .background(Color.Black),
        contentAlignment = Alignment.Center
    ) {
        if (videoTrack != null) {
            // This Box literally matches the exact video frame aspect ratio inside the phone screen:
            // - 100% of every corner (Start menu, taskbar, Minimize/Maximize/Close) is always visible
            // - touch.x / width and touch.y / height are guaranteed 1:1 with the Windows desktop!
            Box(
                modifier = Modifier
                    .fillMaxSize()
                    .padding(bottom = if (showKeyboardBar || showShortcuts) 0.dp else 54.dp),
                contentAlignment = Alignment.Center
            ) {
                Box(
                    modifier = Modifier
                        .aspectRatio(videoAspect, matchHeightConstraintsFirst = isLandscape)
                        .onSizeChanged { videoBoxSize = it }
                        .pointerInput(videoBoxSize, trackpadMode, dragMode, isCameraMode) {
                            var scrollAccum = 0f
                            var threeFingerX = 0f
                            var threeFingerTriggered = false
                            var dragging = false
                            awaitEachGesture {
                                awaitFirstDown(requireUnconsumed = false)
                                threeFingerX = 0f
                                threeFingerTriggered = false
                                do {
                                    val event = awaitPointerEvent()
                                    val pressedCount = event.changes.count { it.pressed }
                                    if (pressedCount >= 3 && !isCameraMode) {
                                        val pan = event.calculatePan()
                                        threeFingerX += pan.x
                                        if (!threeFingerTriggered && kotlin.math.abs(threeFingerX) >= 90f) {
                                            threeFingerTriggered = true
                                            haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                                            if (threeFingerX > 0) {
                                                onShortcut("alt+tab")
                                            } else {
                                                onShortcut("win+d")
                                            }
                                        }
                                        event.changes.forEach { it.consume() }
                                    } else if (pressedCount == 2) {
                                        val zoom = event.calculateZoom()
                                        val pan = event.calculatePan()
                                        if (kotlin.math.abs(zoom - 1f) <= 0.05f && kotlin.math.abs(pan.y) > 0.5f) {
                                            scrollAccum += pan.y
                                            if (kotlin.math.abs(scrollAccum) >= 18f) {
                                                val wheelDelta = (scrollAccum * 3.5f).toInt().coerceIn(-240, 240)
                                                onMouseScroll(0, wheelDelta)
                                                scrollAccum = 0f
                                            }
                                        }
                                        event.changes.forEach { it.consume() }
                                    } else if (pressedCount == 1 && !isCameraMode && dragMode) {
                                        val pan = event.calculatePan()
                                        val ch = event.changes.firstOrNull { it.pressed }
                                        if (ch != null && videoBoxSize.width > 0 && videoBoxSize.height > 0) {
                                            val nx = if (trackpadMode) {
                                                (lastTapX + pan.x / videoBoxSize.width).coerceIn(0.0, 1.0)
                                            } else {
                                                (ch.position.x / videoBoxSize.width).coerceIn(0f, 1f).toDouble()
                                            }
                                            val ny = if (trackpadMode) {
                                                (lastTapY + pan.y / videoBoxSize.height).coerceIn(0.0, 1.0)
                                            } else {
                                                (ch.position.y / videoBoxSize.height).coerceIn(0f, 1f).toDouble()
                                            }
                                            lastTapX = nx; lastTapY = ny
                                            if (!dragging) {
                                                dragging = true
                                                haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                                                onMouseMove(nx, ny)
                                                onMouseButton("left", "down", nx, ny)
                                            } else if (pan != Offset.Zero) {
                                                onMouseMove(nx, ny)
                                            }
                                            event.changes.forEach { it.consume() }
                                        }
                                    } else if (pressedCount == 1 && trackpadMode && !isCameraMode) {
                                        val pan = event.calculatePan()
                                        if (pan != Offset.Zero && videoBoxSize.width > 0 && videoBoxSize.height > 0) {
                                            lastTapX = (lastTapX + pan.x / videoBoxSize.width).coerceIn(0.0, 1.0)
                                            lastTapY = (lastTapY + pan.y / videoBoxSize.height).coerceIn(0.0, 1.0)
                                            onMouseMove(lastTapX, lastTapY)
                                        }
                                    }
                                } while (event.changes.any { it.pressed })
                                if (dragging) {
                                    onMouseButton("left", "up", lastTapX, lastTapY)
                                    dragging = false
                                }
                                scrollAccum = 0f
                            }
                        }
                        .pointerInput(videoBoxSize, trackpadMode, dragMode, isCameraMode) {
                            detectTapGestures(
                                onTap = { pos ->
                                    if (isCameraMode || dragMode) return@detectTapGestures
                                    haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                                    if (trackpadMode) {
                                        onMouseButton("left", "click", lastTapX, lastTapY)
                                    } else if (videoBoxSize.width > 0 && videoBoxSize.height > 0) {
                                        val nx = (pos.x / videoBoxSize.width).coerceIn(0f, 1f).toDouble()
                                        val ny = (pos.y / videoBoxSize.height).coerceIn(0f, 1f).toDouble()
                                        lastTapX = nx; lastTapY = ny
                                        onMouseMove(nx, ny)
                                        onMouseButton("left", "click", nx, ny)
                                    }
                                },
                                onDoubleTap = { pos ->
                                    if (isCameraMode || dragMode) return@detectTapGestures
                                    haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                                    if (trackpadMode) {
                                        onMouseButton("left", "double_click", lastTapX, lastTapY)
                                    } else if (videoBoxSize.width > 0 && videoBoxSize.height > 0) {
                                        val nx = (pos.x / videoBoxSize.width).coerceIn(0f, 1f).toDouble()
                                        val ny = (pos.y / videoBoxSize.height).coerceIn(0f, 1f).toDouble()
                                        lastTapX = nx; lastTapY = ny
                                        onMouseMove(nx, ny)
                                        onMouseButton("left", "double_click", nx, ny)
                                    }
                                },
                                onLongPress = { pos ->
                                    if (isCameraMode || dragMode) return@detectTapGestures
                                    haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                                    if (trackpadMode) {
                                        onMouseButton("right", "click", lastTapX, lastTapY)
                                    } else if (videoBoxSize.width > 0 && videoBoxSize.height > 0) {
                                        val nx = (pos.x / videoBoxSize.width).coerceIn(0f, 1f).toDouble()
                                        val ny = (pos.y / videoBoxSize.height).coerceIn(0f, 1f).toDouble()
                                        lastTapX = nx; lastTapY = ny
                                        onMouseMove(nx, ny)
                                        onMouseButton("right", "click", nx, ny)
                                    }
                                }
                            )
                        }
                ) {
                    key(videoTrack) {
                        var rendererRef by remember { mutableStateOf<SurfaceViewRenderer?>(null) }
                        DisposableEffect(videoTrack) {
                            onDispose {
                                rendererRef?.let { r ->
                                    try {
                                        videoTrack.removeSink(r)
                                        r.release()
                                    } catch (_: Exception) {}
                                }
                                rendererRef = null
                            }
                        }
                        AndroidView(
                            modifier = Modifier.fillMaxSize(),
                            factory = { ctx ->
                                SurfaceViewRenderer(ctx).apply {
                                    init(eglContext, object : RendererCommon.RendererEvents {
                                        override fun onFirstFrameRendered() {}
                                        override fun onFrameResolutionChanged(w: Int, h: Int, rotation: Int) {
                                            if (w > 0 && h > 0) {
                                                actualVideoW = w
                                                actualVideoH = h
                                            }
                                        }
                                    })
                                    setScalingType(RendererCommon.ScalingType.SCALE_ASPECT_FIT)
                                    setEnableHardwareScaler(false)
                                    setZOrderMediaOverlay(false)
                                    setMirror(false)
                                    videoTrack.addSink(this)
                                    rendererRef = this
                                }
                            }
                        )
                    }

                    // Exact 1:1 virtual cursor overlay inside the video frame box (desktop mode only)
                    if (!isCameraMode) Canvas(modifier = Modifier.fillMaxSize()) {
                        val cx = lastTapX.toFloat() * size.width
                        val cy = lastTapY.toFloat() * size.height
                        val arrow = Path().apply {
                            moveTo(cx, cy)
                            lineTo(cx, cy + 26f)
                            lineTo(cx + 7f, cy + 19f)
                            lineTo(cx + 14f, cy + 29f)
                            lineTo(cx + 19f, cy + 26f)
                            lineTo(cx + 12f, cy + 16f)
                            lineTo(cx + 21f, cy + 16f)
                            close()
                        }
                        drawPath(arrow, color = Color.Black, style = Stroke(width = 4f))
                        drawPath(arrow, color = Color.White)
                    }
                    // Right-edge vertical scrollbar strip in Trackpad mode for effortless one-finger scrolling
                    if (trackpadMode && !isCameraMode) {
                        Box(
                            modifier = Modifier
                                .align(Alignment.CenterEnd)
                                .fillMaxHeight(0.62f)
                                .width(22.dp)
                                .padding(end = 4.dp)
                                .background(Color(0x660B1018), RoundedCornerShape(12.dp))
                                .pointerInput(Unit) {
                                    var scrollAcc = 0f
                                    awaitEachGesture {
                                        awaitFirstDown(requireUnconsumed = false)
                                        do {
                                            val ev = awaitPointerEvent()
                                            val dy = ev.calculatePan().y
                                            if (kotlin.math.abs(dy) > 0.5f) {
                                                scrollAcc += dy
                                                if (kotlin.math.abs(scrollAcc) >= 12f) {
                                                    val delta = (-scrollAcc * 4f).toInt().coerceIn(-240, 240)
                                                    onMouseScroll(0, delta)
                                                    scrollAcc = 0f
                                                }
                                            }
                                            ev.changes.forEach { it.consume() }
                                        } while (ev.changes.any { it.pressed })
                                        scrollAcc = 0f
                                    }
                                }
                        )
                    }
                }
            }
        } else {
            Column(
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(12.dp),
                modifier = Modifier.padding(24.dp)
            ) {
                Icon(
                    Icons.Default.DesktopWindows,
                    contentDescription = null,
                    modifier = Modifier.size(56.dp),
                    tint = MaterialTheme.colorScheme.primary
                )
                Text(
                    if (isConnected) "Ready to stream your laptop" else "Connecting to your laptop...",
                    style = MaterialTheme.typography.titleMedium,
                    color = Color.White
                )
                Button(
                    onClick = onStartSession,
                    shape = RoundedCornerShape(12.dp),
                    contentPadding = PaddingValues(horizontal = 24.dp, vertical = 12.dp)
                ) {
                    Icon(Icons.Default.PlayArrow, contentDescription = null)
                    Spacer(Modifier.width(8.dp))
                    Text("Start Remote Desktop")
                }
            }
        }

        // Bottom-anchored control pill so Windows' top title bar (Minimize/Maximize/Close) is NEVER covered
        if (videoTrack != null) {
            Column(
                modifier = Modifier
                    .align(Alignment.BottomCenter)
                    .navigationBarsPadding()
                    .fillMaxWidth(),
                horizontalAlignment = Alignment.CenterHorizontally
            ) {
                if (cameraError != null) {
                    Surface(
                        color = Color(0xE67F1D1D),
                        shape = RoundedCornerShape(10.dp),
                        modifier = Modifier.padding(bottom = 4.dp, start = 12.dp, end = 12.dp)
                    ) {
                        Text(
                            text = cameraError,
                            style = MaterialTheme.typography.labelSmall,
                            color = Color.White,
                            modifier = Modifier.padding(horizontal = 10.dp, vertical = 4.dp)
                        )
                    }
                }
                Surface(
                    color = Color(0xCC0B1018),
                    shape = RoundedCornerShape(24.dp),
                    modifier = Modifier.padding(bottom = 6.dp, start = 8.dp, end = 8.dp)
                ) {
                    Row(
                        modifier = Modifier.padding(horizontal = 10.dp, vertical = 4.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(2.dp)
                    ) {
                        val fpsText = if (stats != null && stats.width > 0) "${"%.0f".format(stats.encodeFps)}fps" else "Live"
                        val statusLabel = if (!dataChannelOpen) "○ ICE" else if (isCameraMode) "● CAM" else "● $fpsText"
                        Text(
                            text = statusLabel,
                            style = MaterialTheme.typography.labelSmall,
                            color = if (!dataChannelOpen) Color(0xFFFBBF24) else if (isCameraMode) Color(0xFFF87171) else Color(0xFF4ADE80),
                            modifier = Modifier.padding(end = 6.dp)
                        )
                        Box {
                            IconButton(
                                modifier = Modifier.size(34.dp),
                                onClick = {
                                    if (isCameraMode) {
                                        onSetVideoSource("desktop", "")
                                    } else {
                                        onListCameras()
                                        if (cameraDevices.size > 1) {
                                            showCameraMenu = true
                                        } else {
                                            onSetVideoSource("camera", cameraDevices.firstOrNull() ?: "")
                                        }
                                    }
                                }
                            ) {
                                Icon(
                                    if (isCameraMode) Icons.Default.DesktopWindows else Icons.Default.Videocam,
                                    contentDescription = if (isCameraMode) "Back to Desktop" else "View PC Camera",
                                    tint = if (isCameraMode) Color(0xFFF87171) else Color.White,
                                    modifier = Modifier.size(18.dp)
                                )
                            }
                            DropdownMenu(
                                expanded = showCameraMenu,
                                onDismissRequest = { showCameraMenu = false }
                            ) {
                                cameraDevices.forEach { dev ->
                                    DropdownMenuItem(
                                        text = { Text(dev) },
                                        onClick = {
                                            showCameraMenu = false
                                            onSetVideoSource("camera", dev)
                                        }
                                    )
                                }
                            }
                        }
                        IconButton(
                            modifier = Modifier.size(34.dp),
                            onClick = {
                                haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                                onTogglePrivacy()
                            }
                        ) {
                            Icon(
                                if (privacyMode) Icons.Default.VisibilityOff else Icons.Default.Visibility,
                                contentDescription = if (privacyMode) "Show PC Screen" else "Blank PC Screen (Privacy)",
                                tint = if (privacyMode) Color(0xFFFBBF24) else Color.White,
                                modifier = Modifier.size(18.dp)
                            )
                        }
                        IconButton(
                            modifier = Modifier.size(34.dp),
                            onClick = onToggleAudio
                        ) {
                            Icon(
                                if (systemAudioEnabled) Icons.Default.VolumeUp else Icons.Default.VolumeOff,
                                contentDescription = if (systemAudioEnabled) "Mute PC Audio" else "Enable PC Audio",
                                tint = if (systemAudioEnabled) Color(0xFF4ADE80) else Color.White,
                                modifier = Modifier.size(18.dp)
                            )
                        }
                        IconButton(
                            modifier = Modifier.size(34.dp),
                            onClick = {
                                isLandscape = !isLandscape
                                (context as? Activity)?.requestedOrientation = if (isLandscape) {
                                    ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE
                                } else {
                                    ActivityInfo.SCREEN_ORIENTATION_PORTRAIT
                                }
                            }
                        ) {
                            Icon(
                                if (isLandscape) Icons.Default.ScreenRotation else Icons.Default.StayCurrentLandscape,
                                contentDescription = "Rotate",
                                tint = Color.White,
                                modifier = Modifier.size(18.dp)
                            )
                        }
                        IconButton(
                            modifier = Modifier.size(34.dp),
                            onClick = { trackpadMode = !trackpadMode }
                        ) {
                            Icon(
                                if (trackpadMode) Icons.Default.Mouse else Icons.Default.TouchApp,
                                contentDescription = "Touch / Trackpad",
                                tint = if (trackpadMode) MaterialTheme.colorScheme.primary else Color.White,
                                modifier = Modifier.size(18.dp)
                            )
                        }
                        if ((stats?.monitorCount ?: 1) > 1) {
                            TextButton(
                                onClick = {
                                    val next = ((stats?.monitorIndex ?: 0) + 1) % (stats?.monitorCount ?: 1)
                                    onSelectMonitor(next)
                                },
                                contentPadding = PaddingValues(horizontal = 4.dp, vertical = 0.dp),
                                modifier = Modifier.height(30.dp)
                            ) {
                                Text("M${(stats?.monitorIndex ?: 0) + 1}", style = MaterialTheme.typography.labelSmall, color = Color.White)
                            }
                        }
                        IconButton(
                            modifier = Modifier.size(34.dp),
                            onClick = { showKeyboardBar = !showKeyboardBar }
                        ) {
                            Icon(Icons.Default.Keyboard, contentDescription = "Keyboard", tint = if (showKeyboardBar) MaterialTheme.colorScheme.primary else Color.White, modifier = Modifier.size(18.dp))
                        }
                        IconButton(
                            modifier = Modifier.size(34.dp),
                            onClick = { showShortcuts = !showShortcuts }
                        ) {
                            Icon(Icons.Default.Tune, contentDescription = "Shortcuts", tint = if (showShortcuts) MaterialTheme.colorScheme.primary else Color.White, modifier = Modifier.size(18.dp))
                        }
                        IconButton(
                            modifier = Modifier.size(34.dp),
                            onClick = onToggleNav
                        ) {
                            Icon(Icons.Default.Menu, contentDescription = "Tabs", tint = Color.White, modifier = Modifier.size(18.dp))
                        }
                        IconButton(
                            modifier = Modifier.size(34.dp),
                            onClick = onDisconnect
                        ) {
                            Icon(Icons.Default.CallEnd, contentDescription = "End", tint = Color(0xFFF87171), modifier = Modifier.size(18.dp))
                        }
                    }
                }

                if (showKeyboardBar) {
                    Surface(color = Color(0xE6121924)) {
                        Row(
                            modifier = Modifier.fillMaxWidth().padding(horizontal = 8.dp, vertical = 4.dp),
                            verticalAlignment = Alignment.CenterVertically
                        ) {
                            OutlinedTextField(
                                value = keyInputText,
                                onValueChange = { next ->
                                    if (next.length > keyInputText.length) {
                                        next.substring(keyInputText.length).forEach { onKeyChar(it) }
                                    } else if (next.length < keyInputText.length) {
                                        onKeyVK(0x08)
                                    }
                                    keyInputText = next
                                },
                                placeholder = { Text("Type keys...") },
                                singleLine = true,
                                keyboardOptions = KeyboardOptions(imeAction = ImeAction.Send),
                                keyboardActions = KeyboardActions(onSend = {
                                    onKeyVK(0x0D)
                                    keyInputText = ""
                                }),
                                modifier = Modifier.weight(1f)
                            )
                            IconButton(onClick = { onKeyVK(0x0D) }) {
                                Icon(Icons.AutoMirrored.Filled.KeyboardReturn, contentDescription = "Enter", tint = Color.White)
                            }
                        }
                    }
                }

                if (showShortcuts) {
                    Surface(color = Color(0xDD0B1018)) {
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .horizontalScroll(rememberScrollState())
                                .padding(horizontal = 8.dp, vertical = 6.dp),
                            horizontalArrangement = Arrangement.spacedBy(6.dp)
                        ) {
                            ToolbarChip(if (dragMode) "Drag: ON" else "Drag: OFF") {
                                haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                                dragMode = !dragMode
                            }
                            ToolbarChip(if (privacyMode) "PC Screen: BLANK" else "PC Screen: NORMAL") {
                                haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                                onTogglePrivacy()
                            }
                            ToolbarChip("R-Click") { onMouseButton("right", "click", lastTapX, lastTapY) }
                            ToolbarChip("Scroll ▲") { onMouseScroll(0, 120) }
                            ToolbarChip("Scroll ▼") { onMouseScroll(0, -120) }
                            ToolbarChip("Esc") { onKeyVK(0x1B) }
                            ToolbarChip("Tab") { onKeyVK(0x09) }
                            ToolbarChip("Ctrl+C") { onShortcut("ctrl+c") }
                            ToolbarChip("Ctrl+V") { onShortcut("ctrl+v") }
                            ToolbarChip("Ctrl+X") { onShortcut("ctrl+x") }
                            ToolbarChip("Ctrl+Z") { onShortcut("ctrl+z") }
                            ToolbarChip("Alt+Tab") { onShortcut("alt+tab") }
                            ToolbarChip("Win+D") { onShortcut("win+d") }
                            ToolbarChip("TaskMgr") { onShortcut("ctrl+shift+esc") }
                            ToolbarChip("720p") { onSelectQuality(1280, 720, 1800) }
                            ToolbarChip("1080p") { onSelectQuality(1920, 1080, 3500) }
                            ToolbarChip("Mute") { onShortcut("vol_mute") }
                            ToolbarChip("Vol-") { onShortcut("vol_down") }
                            ToolbarChip("Vol+") { onShortcut("vol_up") }
                            ToolbarChip("Play/Pause") { onShortcut("media_play_pause") }
                            ToolbarChip("Prev") { onShortcut("media_prev") }
                            ToolbarChip("Next") { onShortcut("media_next") }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun ToolbarChip(label: String, onClick: () -> Unit) {
    FilledTonalButton(
        onClick = onClick,
        shape = RoundedCornerShape(8.dp),
        contentPadding = PaddingValues(horizontal = 10.dp, vertical = 4.dp),
        modifier = Modifier.height(32.dp)
    ) {
        Text(label, style = MaterialTheme.typography.labelSmall)
    }
}

internal fun mapTouchToNormalized(
    touch: Offset,
    viewSize: IntSize,
    videoWidth: Int,
    videoHeight: Int,
    scale: Float,
    pan: Offset
): Pair<Double, Double> {
    if (viewSize.width <= 0 || viewSize.height <= 0) return 0.5 to 0.5
    val nx = (touch.x / viewSize.width.toFloat()).coerceIn(0f, 1f).toDouble()
    val ny = (touch.y / viewSize.height.toFloat()).coerceIn(0f, 1f).toDouble()
    return nx to ny
}
