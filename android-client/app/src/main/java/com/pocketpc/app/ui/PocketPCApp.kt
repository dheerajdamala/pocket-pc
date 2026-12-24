package com.pocketpc.app.ui

import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.shape.RoundedCornerShape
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

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun PocketPCApp(viewModel: MainViewModel) {
    val state by viewModel.uiState.collectAsState()
    val filesState by viewModel.filesState.collectAsState()
    val termState by viewModel.terminalState.collectAsState()
    val appsState by viewModel.appsState.collectAsState()
    val systemState by viewModel.systemState.collectAsState()

    Scaffold(
        topBar = {
            if (state.selectedTab != NavTab.DESKTOP || state.videoTrack == null) {
                TopAppBar(
                    title = {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Icon(
                                Icons.Default.LaptopWindows,
                                contentDescription = null,
                                tint = MaterialTheme.colorScheme.primary
                            )
                            Spacer(Modifier.width(10.dp))
                            Text("PocketPC", fontWeight = FontWeight.Bold)
                        }
                    },
                    actions = {
                        IconButton(onClick = { viewModel.setShowPairDialog(true) }) {
                            Icon(Icons.Default.QrCodeScanner, contentDescription = "Pair Laptop")
                        }
                    },
                    colors = TopAppBarDefaults.topAppBarColors(
                        containerColor = MaterialTheme.colorScheme.surface
                    )
                )
            }
        },
        bottomBar = {
            if (state.selectedTab != NavTab.DESKTOP || state.videoTrack == null) {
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
                            icon = { Icon(icon, contentDescription = tab.label) },
                            label = { Text(tab.label, maxLines = 1) }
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
                    Box(modifier = Modifier.padding(16.dp)) {
                        HomeStatusCard(
                            state = state,
                            onConnectClick = { viewModel.toggleConnect() },
                            onPairClick = { viewModel.setShowPairDialog(true) }
                        )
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
                    onShortcut = { combo -> viewModel.sendShortcut(combo) }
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
                    onCancelTransfer = { viewModel.filesCancelTransfer(it) }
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
                    onSetFontSize = { viewModel.termSetFontSize(it) }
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
                    onTerminateProcess = { viewModel.appsTerminateProcess(it) }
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
                    onRefreshServices = { viewModel.sysRefreshServices(it) },
                    onControlService = { n, a -> viewModel.sysControlService(n, a) },
                    onPowerAction = { viewModel.sysPowerAction(it) },
                    onSetClipboardEnabled = { viewModel.sysSetClipboardEnabled(it) },
                    onPushClipboard = { viewModel.sysPushClipboard(it) },
                    onPullClipboard = { viewModel.sysPullClipboard(it) }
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

                PhaseModuleCard(tab = state.selectedTab, deviceId = state.deviceId)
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
    Card(
        modifier = Modifier.fillMaxWidth(),
        shape = RoundedCornerShape(16.dp),
        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface)
    ) {
        Column(
            modifier = Modifier.padding(18.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp)
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically
            ) {
                Column {
                    Text(
                        text = laptop?.name ?: "No Laptop Paired",
                        style = MaterialTheme.typography.titleLarge,
                        fontWeight = FontWeight.SemiBold
                    )
                    val onlineText = when {
                        laptop == null -> "Tap Pair to link your Windows laptop"
                        laptop.isOnline -> "Online"
                        else -> "Offline"
                    }
                    val statusColor = if (laptop?.isOnline == true) Color(0xFF4ADE80) else MaterialTheme.colorScheme.onSurfaceVariant
                    Text(
                        text = onlineText,
                        style = MaterialTheme.typography.bodyMedium,
                        color = statusColor
                    )
                }

                if (laptop != null) {
                    Button(onClick = onConnectClick) {
                        val label = when (state.signalingState) {
                            ConnectionState.AUTHENTICATED -> "Disconnect"
                            ConnectionState.CONNECTING -> "Connecting..."
                            else -> "Connect"
                        }
                        Text(label)
                    }
                } else {
                    Button(onClick = onPairClick) {
                        Text("Pair")
                    }
                }
            }

            HorizontalDivider(color = MaterialTheme.colorScheme.surfaceVariant)

            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween
            ) {
                MetricChip("Last Seen", laptop?.lastConnection ?: "—")
                MetricChip("Quality", laptop?.connectionQuality ?: "—")
                MetricChip("Battery", laptop?.batteryStatus ?: "—")
            }
        }
    }
}

@Composable
private fun MetricChip(label: String, value: String) {
    Column {
        Text(
            text = label,
            style = MaterialTheme.typography.labelSmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant
        )
        Text(
            text = value,
            style = MaterialTheme.typography.bodyMedium,
            fontWeight = FontWeight.Medium
        )
    }
}

@Composable
private fun PhaseModuleCard(tab: NavTab, deviceId: String) {
    Card(
        modifier = Modifier.fillMaxSize(),
        shape = RoundedCornerShape(16.dp),
        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface)
    ) {
        Column(
            modifier = Modifier
                .fillMaxSize()
                .padding(20.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp)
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
                }
                else -> {
                    Text(
                        text = "${tab.label} module is scaffolded and will be activated in its dedicated phase.",
                        style = MaterialTheme.typography.bodyMedium,
                        color = MaterialTheme.colorScheme.onSurfaceVariant
                    )
                }
            }
        }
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
