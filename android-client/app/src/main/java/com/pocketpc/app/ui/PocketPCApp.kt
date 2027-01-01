package com.pocketpc.app.ui

import androidx.activity.compose.rememberLauncherForActivityResult
import android.content.Intent
import android.net.Uri
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.journeyapps.barcodescanner.ScanContract
import com.journeyapps.barcodescanner.ScanOptions
import com.pocketpc.app.signaling.ConnectionState
import com.pocketpc.app.updater.AppUpdater
import kotlinx.coroutines.launch

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun PocketPCApp(viewModel: MainViewModel) {
    val state by viewModel.uiState.collectAsState()
    val filesState by viewModel.filesState.collectAsState()
    val termState by viewModel.terminalState.collectAsState()
    val appsState by viewModel.appsState.collectAsState()
    val systemState by viewModel.systemState.collectAsState()
    var showNavDuringStream by remember { mutableStateOf(false) }

    val hideChrome = state.selectedTab == NavTab.DESKTOP && state.videoTrack != null && !showNavDuringStream

    Scaffold(
        topBar = {
            if (!hideChrome) {
                TopAppBar(
                    title = {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Surface(
                                shape = RoundedCornerShape(10.dp),
                                color = MaterialTheme.colorScheme.primaryContainer,
                                border = BorderStroke(1.dp, MaterialTheme.colorScheme.primary.copy(alpha = 0.4f)),
                                modifier = Modifier.size(34.dp)
                            ) {
                                Box(contentAlignment = Alignment.Center) {
                                    Icon(
                                        Icons.Default.LaptopWindows,
                                        contentDescription = null,
                                        tint = MaterialTheme.colorScheme.primary,
                                        modifier = Modifier.size(18.dp)
                                    )
                                }
                            }
                            Spacer(Modifier.width(10.dp))
                            Column {
                                Text("PocketPC", fontWeight = FontWeight.Bold, style = MaterialTheme.typography.titleMedium)
                                val pillLabel = when (state.signalingState) {
                                    ConnectionState.AUTHENTICATED -> "Connected"
                                    ConnectionState.CONNECTING -> "Connecting..."
                                    else -> "Ready"
                                }
                                val pillColor = when (state.signalingState) {
                                    ConnectionState.AUTHENTICATED -> Color(0xFF4ADE80)
                                    ConnectionState.CONNECTING -> Color(0xFFFBBF24)
                                    else -> MaterialTheme.colorScheme.onSurfaceVariant
                                }
                                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(5.dp)) {
                                    Box(
                                        modifier = Modifier
                                            .size(6.dp)
                                            .background(pillColor, CircleShape)
                                    )
                                    Text(pillLabel, style = MaterialTheme.typography.labelSmall, color = pillColor)
                                }
                            }
                        }
                    },
                    actions = {
                        FilledTonalIconButton(
                            onClick = { viewModel.setShowPairDialog(true) },
                            colors = IconButtonDefaults.filledTonalIconButtonColors(
                                containerColor = MaterialTheme.colorScheme.surfaceVariant
                            )
                        ) {
                            Icon(Icons.Default.QrCodeScanner, contentDescription = "Pair Laptop", modifier = Modifier.size(20.dp))
                        }
                    },
                    colors = TopAppBarDefaults.topAppBarColors(
                        containerColor = MaterialTheme.colorScheme.surface
                    )
                )
            }
        },
        bottomBar = {
            if (!hideChrome) {
                NavigationBar(containerColor = MaterialTheme.colorScheme.surface) {
                    NavTab.entries.forEach { tab ->
                        val icon = when (tab) {
                            NavTab.DESKTOP -> Icons.Default.DesktopWindows
                            NavTab.FILES -> Icons.Default.Folder
                            NavTab.TERMINAL -> Icons.Default.Terminal
                            NavTab.APPLICATIONS -> Icons.Default.Apps
                            NavTab.SYSTEM -> Icons.Default.Memory
                            NavTab.SETTINGS -> Icons.Default.Settings
                        }
                        NavigationBarItem(
                            selected = state.selectedTab == tab,
                            onClick = { viewModel.selectTab(tab) },
                            icon = { Icon(icon, contentDescription = tab.label, modifier = Modifier.size(20.dp)) },
                            label = { Text(tab.label, maxLines = 1, style = MaterialTheme.typography.labelSmall) },
                            colors = NavigationBarItemDefaults.colors(
                                selectedIconColor = MaterialTheme.colorScheme.primary,
                                selectedTextColor = MaterialTheme.colorScheme.primary,
                                indicatorColor = MaterialTheme.colorScheme.primaryContainer
                            )
                        )
                    }
                }
            }
        }
    ) { padding ->
        if (state.selectedTab == NavTab.DESKTOP) {
            Column(
                modifier = Modifier
                    .fillMaxSize()
                    .padding(padding)
            ) {
                if (state.videoTrack == null) {
                    Column(
                        modifier = Modifier.padding(16.dp),
                        verticalArrangement = Arrangement.spacedBy(8.dp)
                    ) {
                        if (state.pairedLaptops.isNotEmpty()) {
                            Row(
                                modifier = Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()),
                                horizontalArrangement = Arrangement.spacedBy(8.dp),
                                verticalAlignment = Alignment.CenterVertically
                            ) {
                                state.pairedLaptops.forEach { pc ->
                                    FilterChip(
                                        selected = pc.agentId == state.pairedLaptop?.agentId,
                                        onClick = { viewModel.selectLaptop(pc.agentId) },
                                        label = { Text(pc.name) },
                                        leadingIcon = { Icon(Icons.Default.LaptopWindows, contentDescription = null, modifier = Modifier.size(16.dp)) }
                                    )
                                }
                                AssistChip(
                                    onClick = { viewModel.setShowPairDialog(true) },
                                    label = { Text("+ Add PC") }
                                )
                            }
                        }
                        HomeStatusCard(
                            state = state,
                            onConnectClick = { viewModel.toggleConnect() },
                            onPairClick = { viewModel.setShowPairDialog(true) }
                        )
                        state.statusMessage?.let { msg ->
                            Card(
                                colors = CardDefaults.cardColors(
                                    containerColor = MaterialTheme.colorScheme.surfaceVariant
                                ),
                                shape = RoundedCornerShape(10.dp),
                                modifier = Modifier.fillMaxWidth()
                            ) {
                                Text(
                                    text = msg,
                                    modifier = Modifier.padding(10.dp),
                                    style = MaterialTheme.typography.bodySmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant
                                )
                            }
                        }
                    }
                }
                DesktopScreen(
                    eglContext = viewModel.eglContext,
                    videoTrack = state.videoTrack,
                    iceState = state.iceState,
                    dataChannelOpen = state.dataChannelOpen,
                    stats = state.desktopStats,
                    isConnected = state.signalingState == ConnectionState.AUTHENTICATED,
                    onStartSession = { viewModel.startRemoteDesktop() },
                    onDisconnect = { viewModel.endRemoteDesktop() },
                    onMouseMove = { x, y -> viewModel.sendMouseMove(x, y) },
                    onMouseButton = { b, a, x, y -> viewModel.sendMouseButton(b, a, x, y) },
                    onMouseScroll = { dx, dy -> viewModel.sendMouseScroll(dx, dy) },
                    onKeyChar = { ch -> viewModel.sendKeyChar(ch) },
                    onKeyVK = { vk -> viewModel.sendKeyVK(vk) },
                    onShortcut = { combo -> viewModel.sendShortcut(combo) },
                    onSelectMonitor = { idx -> viewModel.selectMonitor(idx) },
                    onSelectQuality = { w, h, br -> viewModel.sendQualityHint(w, h, br) },
                    videoSource = state.videoSource,
                    cameraDevices = state.cameraDevices,
                    cameraError = state.cameraError,
                    onListCameras = { viewModel.requestCameraList() },
                    onSetVideoSource = { src, dev -> viewModel.setVideoSource(src, dev) },
                    systemAudioEnabled = state.systemAudioEnabled,
                    onToggleAudio = { viewModel.toggleSystemAudio() },
                    privacyMode = state.privacyMode,
                    onTogglePrivacy = { viewModel.togglePrivacyMode() },
                    onToggleNav = { showNavDuringStream = !showNavDuringStream }
                )
            }
        } else if (state.selectedTab == NavTab.FILES) {
            Box(
                modifier = Modifier
                    .fillMaxSize()
                    .padding(padding)
            ) {
                FilesScreen(
                    state = filesState,
                    filesChannelOpen = state.filesChannelOpen,
                    onRefresh = { viewModel.filesRefresh() },
                    onLoadDrives = { viewModel.filesLoadDrives() },
                    onOpenPath = { viewModel.filesOpenPath(it) },
                    onBack = { viewModel.filesBack() },
                    onForward = { viewModel.filesForward() },
                    onLoadMore = { viewModel.filesLoadMore() },
                    onSearch = { viewModel.filesSearch(it) },
                    onSort = { viewModel.filesSort(it) },
                    onToggleHidden = { viewModel.filesToggleHidden() },
                    onToggleSelect = { viewModel.filesToggleSelect(it) },
                    onClearSelect = { viewModel.filesClearSelect() },
                    onCopySelected = { p, m -> viewModel.filesCopySelected(p, m) },
                    onPaste = { viewModel.filesPaste() },
                    onCreateFolder = { viewModel.filesCreateFolder(it) },
                    onRename = { p, n -> viewModel.filesRename(p, n) },
                    onDelete = { viewModel.filesDelete(it) },
                    onUploadUris = { viewModel.filesUploadUris(it) },
                    onDownloadToUri = { r, u -> viewModel.filesDownloadToUri(r, u) },
                    onCancelTransfer = { viewModel.filesCancelTransfer(it) },
                    onConnectClick = { viewModel.startRemoteDesktop() }
                )
            }
        } else if (state.selectedTab == NavTab.TERMINAL) {
            Box(
                modifier = Modifier
                    .fillMaxSize()
                    .padding(padding)
            ) {
                TerminalScreen(
                    state = termState,
                    channelOpen = state.terminalChannelOpen,
                    onCreateTab = { viewModel.termCreateTab(it) },
                    onSelectTab = { viewModel.termSelectTab(it) },
                    onCloseTab = { viewModel.termCloseTab(it) },
                    onSendCommand = { c, nl -> viewModel.termSendCommand(c, nl) },
                    onInterrupt = { viewModel.termInterrupt() },
                    onClear = { viewModel.termClear() },
                    onSetFontSize = { viewModel.termSetFontSize(it) },
                    onConnectClick = { viewModel.startRemoteDesktop() }
                )
            }
        } else if (state.selectedTab == NavTab.APPLICATIONS) {
            Box(
                modifier = Modifier
                    .fillMaxSize()
                    .padding(padding)
            ) {
                AppsScreen(
                    state = appsState,
                    channelOpen = state.appsChannelOpen,
                    onRefreshApps = { inc, q -> viewModel.appsRefresh(inc, q) },
                    onRefreshProcesses = { q, s -> viewModel.appsRefreshProcesses(q, s) },
                    onLaunchApp = { viewModel.appsLaunch(it) },
                    onWindowAction = { pid, act -> viewModel.appsWindowAction(pid, act) },
                    onTerminateProcess = { viewModel.appsTerminateProcess(it) },
                    onConnectClick = { viewModel.startRemoteDesktop() }
                )
            }
        } else if (state.selectedTab == NavTab.SYSTEM) {
            Box(
                modifier = Modifier
                    .fillMaxSize()
                    .padding(padding)
            ) {
                SystemScreen(
                    state = systemState,
                    channelOpen = state.systemChannelOpen,
                    onRefreshSnapshot = { viewModel.sysRefreshSnapshot() },
                    onSetProfile = { viewModel.sysSetProfile(it) },
                    onSetKeepAwake = { viewModel.sysSetKeepAwake(it) },
                    onRefreshServices = { viewModel.sysRefreshServices(it) },
                    onControlService = { n, a -> viewModel.sysControlService(n, a) },
                    onPowerAction = { viewModel.sysPowerAction(it) },
                    onSetClipboardEnabled = { viewModel.sysSetClipboardEnabled(it) },
                    onPushClipboard = { viewModel.sysPushClipboard(it) },
                    onPullClipboard = { viewModel.sysPullClipboard(it) },
                    onConnectClick = { viewModel.startRemoteDesktop() }
                )
            }
        } else {
            Column(
                modifier = Modifier
                    .fillMaxSize()
                    .padding(padding)
                    .padding(16.dp),
                verticalArrangement = Arrangement.spacedBy(16.dp)
            ) {
                HomeStatusCard(
                    state = state,
                    onConnectClick = { viewModel.toggleConnect() },
                    onPairClick = { viewModel.setShowPairDialog(true) }
                )

                state.statusMessage?.let { msg ->
                    Card(
                        colors = CardDefaults.cardColors(
                            containerColor = MaterialTheme.colorScheme.surfaceVariant
                        ),
                        shape = RoundedCornerShape(12.dp)
                    ) {
                        Text(
                            text = msg,
                            modifier = Modifier.padding(12.dp),
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant
                        )
                    }
                }

                PhaseModuleCard(
                    tab = state.selectedTab,
                    deviceId = state.deviceId,
                    signalingUrl = state.pairedLaptop?.signalingUrl ?: "",
                    wolMac = viewModel.getWolMac(),
                    onSendWol = { viewModel.sendWakeOnLan(it) },
                    biometricEnabled = viewModel.isBiometricEnabled(),
                    onToggleBiometric = { viewModel.setBiometricEnabled(it) },
                    onUpdateSignalingUrl = { viewModel.updateSignalingUrl(it) },
                    onForgetLaptop = { viewModel.forgetLaptop() },
                    onOpenPair = { viewModel.setShowPairDialog(true) }
                )
            }
        }
    }

    if (state.showPairDialog) {
        PairQrDialog(
            onDismiss = { viewModel.setShowPairDialog(false) },
            onPairJson = { viewModel.pairWithQrJson(it) }
        )
    }
}

@Composable
private fun HomeStatusCard(
    state: MainUiState,
    onConnectClick: () -> Unit,
    onPairClick: () -> Unit
) {
    val laptop = state.pairedLaptop
    val isAuthed = state.signalingState == ConnectionState.AUTHENTICATED
    val isOnline = laptop?.isOnline == true || isAuthed
    Card(
        modifier = Modifier.fillMaxWidth(),
        shape = RoundedCornerShape(18.dp),
        border = BorderStroke(1.dp, if (isOnline) Color(0x554ADE80) else MaterialTheme.colorScheme.outline),
        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface)
    ) {
        Column(
            modifier = Modifier.padding(18.dp),
            verticalArrangement = Arrangement.spacedBy(14.dp)
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically
            ) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                    modifier = Modifier.weight(1f)
                ) {
                    Surface(
                        shape = RoundedCornerShape(14.dp),
                        color = if (isOnline) Color(0x1E4ADE80) else MaterialTheme.colorScheme.surfaceVariant,
                        modifier = Modifier.size(44.dp)
                    ) {
                        Box(contentAlignment = Alignment.Center) {
                            Icon(
                                Icons.Default.LaptopWindows,
                                contentDescription = null,
                                tint = if (isOnline) Color(0xFF4ADE80) else MaterialTheme.colorScheme.primary,
                                modifier = Modifier.size(24.dp)
                            )
                        }
                    }
                    Column {
                        Text(
                            text = laptop?.name ?: "No Laptop Paired",
                            style = MaterialTheme.typography.titleMedium,
                            fontWeight = FontWeight.Bold
                        )
                        val onlineText = when {
                            laptop == null -> "Tap Pair to link your PC"
                            isOnline -> "Online"
                            else -> "Offline"
                        }
                        val statusColor = if (isOnline) Color(0xFF4ADE80) else MaterialTheme.colorScheme.onSurfaceVariant
                        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                            Box(modifier = Modifier.size(7.dp).background(statusColor, CircleShape))
                            Text(
                                text = onlineText,
                                style = MaterialTheme.typography.labelMedium,
                                color = statusColor
                            )
                        }
                    }
                }

                if (laptop != null) {
                    Button(
                        onClick = onConnectClick,
                        shape = RoundedCornerShape(12.dp),
                        contentPadding = PaddingValues(horizontal = 16.dp, vertical = 10.dp),
                        colors = if (isAuthed) {
                            ButtonDefaults.buttonColors(containerColor = MaterialTheme.colorScheme.error.copy(alpha = 0.16f), contentColor = MaterialTheme.colorScheme.error)
                        } else {
                            ButtonDefaults.buttonColors()
                        }
                    ) {
                        val label = when (state.signalingState) {
                            ConnectionState.AUTHENTICATED -> "Disconnect"
                            ConnectionState.CONNECTING -> "Linking..."
                            else -> "Connect"
                        }
                        Text(label, fontWeight = FontWeight.SemiBold)
                    }
                } else {
                    Button(
                        onClick = onPairClick,
                        shape = RoundedCornerShape(12.dp)
                    ) {
                        Icon(Icons.Default.QrCodeScanner, contentDescription = null, modifier = Modifier.size(16.dp))
                        Spacer(Modifier.width(6.dp))
                        Text("Pair")
                    }
                }
            }

            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(8.dp)
            ) {
                MetricChip("Last Seen", laptop?.lastConnection ?: "—", Modifier.weight(1f))
                MetricChip("Quality", laptop?.connectionQuality ?: "—", Modifier.weight(1f))
                MetricChip("Battery", laptop?.batteryStatus ?: "—", Modifier.weight(1f))
            }
        }
    }
}

@Composable
private fun MetricChip(label: String, value: String, modifier: Modifier = Modifier) {
    Surface(
        modifier = modifier,
        shape = RoundedCornerShape(12.dp),
        color = MaterialTheme.colorScheme.surfaceVariant,
        border = BorderStroke(1.dp, MaterialTheme.colorScheme.outline.copy(alpha = 0.6f))
    ) {
        Column(modifier = Modifier.padding(horizontal = 10.dp, vertical = 8.dp)) {
            Text(
                text = label,
                style = MaterialTheme.typography.labelSmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant
            )
            Text(
                text = value,
                style = MaterialTheme.typography.bodySmall,
                fontWeight = FontWeight.SemiBold,
                maxLines = 1
            )
        }
    }
}

@Composable
private fun PhaseModuleCard(
    tab: NavTab,
    deviceId: String,
    signalingUrl: String,
    wolMac: String,
    onSendWol: (String) -> Unit,
    biometricEnabled: Boolean,
    onToggleBiometric: (Boolean) -> Unit,
    onUpdateSignalingUrl: (String) -> Unit,
    onForgetLaptop: () -> Unit,
    onOpenPair: () -> Unit
) {
    var urlInput by remember(signalingUrl) { mutableStateOf(signalingUrl) }
    var macInput by remember(wolMac) { mutableStateOf(wolMac) }
    var bioChecked by remember(biometricEnabled) { mutableStateOf(biometricEnabled) }
    var showForgetConfirm by remember { mutableStateOf(false) }

    Card(
        modifier = Modifier.fillMaxSize(),
        shape = RoundedCornerShape(18.dp),
        border = BorderStroke(1.dp, MaterialTheme.colorScheme.outline),
        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface)
    ) {
        Column(
            modifier = Modifier
                .fillMaxSize()
                .verticalScroll(rememberScrollState())
                .padding(20.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp)
        ) {
            Text(
                text = tab.label,
                style = MaterialTheme.typography.titleMedium,
                fontWeight = FontWeight.SemiBold
            )
            when (tab) {
                NavTab.SETTINGS -> {
                    Text(
                        text = "Android Device ID:\n$deviceId",
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant
                    )
                    HorizontalDivider()
                    OutlinedTextField(
                        value = urlInput,
                        onValueChange = { urlInput = it },
                        label = { Text("Signaling Server URL") },
                        placeholder = { Text("wss://pocketpc.yourdomain.com/ws") },
                        singleLine = true,
                        modifier = Modifier.fillMaxWidth()
                    )
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        Button(
                            onClick = { onUpdateSignalingUrl(urlInput) },
                            enabled = urlInput.isNotBlank() && signalingUrl.isNotBlank(),
                            modifier = Modifier.weight(1f)
                        ) { Text("Save URL") }
                        OutlinedButton(onClick = onOpenPair, modifier = Modifier.weight(1f)) {
                            Text("Re-pair")
                        }
                    }
                    if (signalingUrl.isNotBlank()) {
                        TextButton(onClick = { showForgetConfirm = true }) {
                            Text("Forget Paired Laptop", color = MaterialTheme.colorScheme.error)
                        }
                    }
                    HorizontalDivider()
                    OutlinedTextField(
                        value = macInput,
                        onValueChange = { macInput = it },
                        label = { Text("Wake-on-LAN MAC Address") },
                        placeholder = { Text("AA:BB:CC:DD:EE:FF") },
                        singleLine = true,
                        modifier = Modifier.fillMaxWidth()
                    )
                    OutlinedButton(
                        onClick = { onSendWol(macInput) },
                        enabled = macInput.isNotBlank(),
                        modifier = Modifier.fillMaxWidth()
                    ) { Text("Wake PC (Send Magic Packet)") }
                    HorizontalDivider()
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically
                    ) {
                        Column(modifier = Modifier.weight(1f)) {
                            Text("App Lock Preference", style = MaterialTheme.typography.bodyMedium)
                            Text("Require biometric unlock (saved preference)", style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                        Switch(checked = bioChecked, onCheckedChange = { bioChecked = it; onToggleBiometric(it) })
                    }
                    HorizontalDivider()
                    val updCtx = androidx.compose.ui.platform.LocalContext.current
                    val updScope = rememberCoroutineScope()
                    var updStatus by remember { mutableStateOf("Current version: v${AppUpdater.CURRENT_VERSION}") }
                    var updUrl by remember { mutableStateOf("") }
                    Text(updStatus, style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        OutlinedButton(
                            onClick = {
                                updStatus = "Checking for updates..."
                                updScope.launch {
                                    try {
                                        val info = AppUpdater.checkForUpdates()
                                        updStatus = info.message
                                        updUrl = if (info.updateAvailable) info.downloadUrl else ""
                                    } catch (e: Exception) {
                                        updStatus = "Update check failed: ${e.message}"
                                    }
                                }
                            },
                            modifier = Modifier.weight(1f)
                        ) { Text("Check Updates") }
                        if (updUrl.isNotBlank()) {
                            Button(
                                onClick = {
                                    updCtx.startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(updUrl)))
                                },
                                modifier = Modifier.weight(1f)
                            ) { Text("Download") }
                        }
                    }
                }
                else -> {
                    Text(
                        text = "${tab.label} module ready.",
                        style = MaterialTheme.typography.bodyMedium,
                        color = MaterialTheme.colorScheme.onSurfaceVariant
                    )
                }
            }
        }
    }

    if (showForgetConfirm) {
        AlertDialog(
            onDismissRequest = { showForgetConfirm = false },
            title = { Text("Forget Laptop?") },
            text = { Text("This removes the saved laptop identity on this phone. You will need to scan a new QR code to reconnect.") },
            confirmButton = {
                Button(
                    onClick = { showForgetConfirm = false; onForgetLaptop() },
                    colors = ButtonDefaults.buttonColors(containerColor = MaterialTheme.colorScheme.error)
                ) { Text("Forget") }
            },
            dismissButton = {
                TextButton(onClick = { showForgetConfirm = false }) { Text("Cancel") }
            }
        )
    }
}

@Composable
private fun PairQrDialog(
    onDismiss: () -> Unit,
    onPairJson: (String) -> Unit
) {
    var qrText by remember { mutableStateOf("") }
    var scanError by remember { mutableStateOf<String?>(null) }

    val qrLauncher = rememberLauncherForActivityResult(ScanContract()) { result ->
        val contents = result.contents
        if (!contents.isNullOrBlank()) {
            onPairJson(contents)
        } else {
            scanError = "QR scan cancelled or empty."
        }
    }

    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text("Pair Windows Laptop") },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                Button(
                    onClick = {
                        scanError = null
                        val options = ScanOptions().apply {
                            setDesiredBarcodeFormats(ScanOptions.QR_CODE)
                            setPrompt("Scan the QR code displayed by pocketpc-agent --pair")
                            setBeepEnabled(false)
                            setOrientationLocked(false)
                        }
                        qrLauncher.launch(options)
                    },
                    modifier = Modifier.fillMaxWidth()
                ) {
                    Icon(Icons.Default.QrCodeScanner, contentDescription = null)
                    Spacer(Modifier.width(8.dp))
                    Text("Scan QR Code with Camera")
                }
                scanError?.let {
                    Text(it, style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.error)
                }
                HorizontalDivider()
                Text(
                    "Or paste the QR JSON payload manually:",
                    style = MaterialTheme.typography.bodySmall
                )
                OutlinedTextField(
                    value = qrText,
                    onValueChange = { qrText = it },
                    label = { Text("QR JSON Payload") },
                    minLines = 3,
                    maxLines = 6,
                    modifier = Modifier.fillMaxWidth()
                )
            }
        },
        confirmButton = {
            Button(
                onClick = { onPairJson(qrText) },
                enabled = qrText.isNotBlank()
            ) {
                Text("Pair")
            }
        },
        dismissButton = {
            TextButton(onClick = onDismiss) {
                Text("Cancel")
            }
        }
    )
}
