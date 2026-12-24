package com.pocketpc.app.ui

import android.app.Activity
import android.content.pm.ActivityInfo
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.gestures.detectTransformGestures
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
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
    onShortcut: (String) -> Unit
) {
    val context = LocalContext.current
    var isFullscreen by remember { mutableStateOf(false) }
    var showKeyboardBar by remember { mutableStateOf(false) }
    var keyInputText by remember { mutableStateOf("") }

    var scale by remember { mutableFloatStateOf(1f) }
    var panOffset by remember { mutableStateOf(Offset.Zero) }
    var viewSize by remember { mutableStateOf(IntSize.Zero) }

    val videoW = (stats?.width ?: 1920).coerceAtLeast(1)
    val videoH = (stats?.height ?: 1080).coerceAtLeast(1)

    Column(modifier = Modifier.fillMaxSize()) {
        // Top control & telemetry bar
        Surface(color = MaterialTheme.colorScheme.surface) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 12.dp, vertical = 6.dp),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically
            ) {
                Column {
                    val statusLabel = when {
                        videoTrack != null && dataChannelOpen -> "Live (${stats?.iceType ?: "P2P"})"
                        iceState == PeerConnection.IceConnectionState.CHECKING -> "Connecting ICE..."
                        isConnected -> "Signaling Ready"
                        else -> "Offline"
                    }
                    Text(statusLabel, style = MaterialTheme.typography.labelLarge, color = Color(0xFF4ADE80))
                    if (stats != null && stats.width > 0) {
                        Text(
                            "${stats.width}x${stats.height} | ${"%.1f".format(stats.encodeFps)} FPS | ${stats.codec}",
                            style = MaterialTheme.typography.labelSmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant
                        )
                    }
                }

                Row(horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                    IconButton(onClick = {
                        scale = 1f
                        panOffset = Offset.Zero
                    }) {
                        Icon(Icons.Default.FitScreen, contentDescription = "Fit to Screen")
                    }
                    IconButton(onClick = { showKeyboardBar = !showKeyboardBar }) {
                        Icon(Icons.Default.Keyboard, contentDescription = "Keyboard")
                    }
                    IconButton(onClick = {
                        isFullscreen = !isFullscreen
                        (context as? Activity)?.requestedOrientation = if (isFullscreen) {
                            ActivityInfo.SCREEN_ORIENTATION_LANDSCAPE
                        } else {
                            ActivityInfo.SCREEN_ORIENTATION_UNSPECIFIED
                        }
                    }) {
                        Icon(
                            if (isFullscreen) Icons.Default.FullscreenExit else Icons.Default.Fullscreen,
                            contentDescription = "Toggle Landscape"
                        )
                    }
                    if (videoTrack != null) {
                        Button(
                            onClick = onDisconnect,
                            colors = ButtonDefaults.buttonColors(containerColor = MaterialTheme.colorScheme.error),
                            contentPadding = PaddingValues(horizontal = 10.dp, vertical = 4.dp)
                        ) {
                            Text("End", style = MaterialTheme.typography.labelMedium)
                        }
                    } else {
                        Button(
                            onClick = onStartSession,
                            contentPadding = PaddingValues(horizontal = 12.dp, vertical = 4.dp)
                        ) {
                            Text("Stream", style = MaterialTheme.typography.labelMedium)
                        }
                    }
                }
            }
        }

        // Remote Video Viewport
        Box(
            modifier = Modifier
                .weight(1f)
                .fillMaxWidth()
                .background(Color.Black)
                .onSizeChanged { viewSize = it }
                .pointerInput(videoW, videoH, scale, panOffset, viewSize) {
                    detectTransformGestures { _, pan, zoom, _ ->
                        if (zoom != 1f) {
                            scale = (scale * zoom).coerceIn(1f, 4f)
                            if (scale == 1f) panOffset = Offset.Zero
                        } else if (scale > 1f) {
                            panOffset += pan
                        } else {
                            // 1-finger drag at 1x zoom acts as mouse move
                            // Also handled on tap/drag below
                        }
                    }
                }
                .pointerInput(videoW, videoH, scale, panOffset, viewSize) {
                    detectTapGestures(
                        onTap = { pos ->
                            val (nx, ny) = mapTouchToNormalized(pos, viewSize, videoW, videoH, scale, panOffset)
                            onMouseMove(nx, ny)
                            onMouseButton("left", "click", nx, ny)
                        },
                        onDoubleTap = { pos ->
                            val (nx, ny) = mapTouchToNormalized(pos, viewSize, videoW, videoH, scale, panOffset)
                            onMouseMove(nx, ny)
                            onMouseButton("left", "double_click", nx, ny)
                        },
                        onLongPress = { pos ->
                            val (nx, ny) = mapTouchToNormalized(pos, viewSize, videoW, videoH, scale, panOffset)
                            onMouseMove(nx, ny)
                            onMouseButton("right", "click", nx, ny)
                        }
                    )
                },
            contentAlignment = Alignment.Center
        ) {
            if (videoTrack != null) {
                var rendererRef by remember { mutableStateOf<SurfaceViewRenderer?>(null) }
                DisposableEffect(videoTrack) {
                    onDispose {
                        rendererRef?.let { videoTrack.removeSink(it) }
                    }
                }
                AndroidView(
                    modifier = Modifier
                        .fillMaxSize()
                        .graphicsLayer(
                            scaleX = scale,
                            scaleY = scale,
                            translationX = panOffset.x,
                            translationY = panOffset.y
                        ),
                    factory = { ctx ->
                        SurfaceViewRenderer(ctx).apply {
                            init(eglContext, null)
                            setScalingType(RendererCommon.ScalingType.SCALE_ASPECT_FIT)
                            setEnableHardwareScaler(true)
                            videoTrack.addSink(this)
                            rendererRef = this
                        }
                    },
                    update = { view ->
                        rendererRef = view
                    }
                )
            } else {
                Column(horizontalAlignment = Alignment.CenterHorizontally) {
                    Icon(
                        Icons.Default.DesktopWindows,
                        contentDescription = null,
                        modifier = Modifier.size(48.dp),
                        tint = MaterialTheme.colorScheme.onSurfaceVariant
                    )
                    Spacer(Modifier.height(8.dp))
                    Text(
                        "Tap Stream to start live Windows desktop",
                        color = MaterialTheme.colorScheme.onSurfaceVariant
                    )
                }
            }
        }

        // Keyboard input bar
        if (showKeyboardBar) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .background(MaterialTheme.colorScheme.surfaceVariant)
                    .padding(horizontal = 8.dp, vertical = 4.dp),
                verticalAlignment = Alignment.CenterVertically
            ) {
                OutlinedTextField(
                    value = keyInputText,
                    onValueChange = { next ->
                        if (next.length > keyInputText.length) {
                            val added = next.substring(keyInputText.length)
                            added.forEach { onKeyChar(it) }
                        } else if (next.length < keyInputText.length) {
                            onKeyVK(0x08) // VK_BACK
                        }
                        keyInputText = next
                    },
                    placeholder = { Text("Type here to send keys...") },
                    singleLine = true,
                    keyboardOptions = KeyboardOptions(imeAction = ImeAction.Send),
                    keyboardActions = KeyboardActions(onSend = {
                        onKeyVK(0x0D) // VK_RETURN
                        keyInputText = ""
                    }),
                    modifier = Modifier.weight(1f)
                )
                Spacer(Modifier.width(6.dp))
                IconButton(onClick = { onKeyVK(0x0D) }) {
                    Icon(Icons.Default.KeyboardReturn, contentDescription = "Enter")
                }
            }
        }

        // Shortcut & Mouse Action Toolbar
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .background(MaterialTheme.colorScheme.surface)
                .horizontalScroll(rememberScrollState())
                .padding(horizontal = 8.dp, vertical = 6.dp),
            horizontalArrangement = Arrangement.spacedBy(6.dp)
        ) {
            ToolbarChip("R-Click") { onMouseButton("right", "click", 0.5, 0.5) }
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

    val vw = viewSize.width.toFloat()
    val vh = viewSize.height.toFloat()
    val cx = vw / 2f
    val cy = vh / 2f

    // Invert graphicsLayer transform (scale around center + translation)
    val unscaledX = (touch.x - pan.x - cx) / scale + cx
    val unscaledY = (touch.y - pan.y - cy) / scale + cy

    // Account for SCALE_ASPECT_FIT letterboxing
    val videoAspect = videoWidth.toFloat() / videoHeight.toFloat()
    val viewAspect = vw / vh
    val renderW: Float
    val renderH: Float
    if (viewAspect > videoAspect) {
        renderH = vh
        renderW = vh * videoAspect
    } else {
        renderW = vw
        renderH = vw / videoAspect
    }
    val left = (vw - renderW) / 2f
    val top = (vh - renderH) / 2f

    val nx = ((unscaledX - left) / renderW).coerceIn(0f, 1f).toDouble()
    val ny = ((unscaledY - top) / renderH).coerceIn(0f, 1f).toDouble()
    return nx to ny
}
