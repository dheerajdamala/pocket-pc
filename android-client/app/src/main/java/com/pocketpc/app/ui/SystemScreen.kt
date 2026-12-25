package com.pocketpc.app.ui

import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.pocketpc.app.files.formatByteSize
import com.pocketpc.app.system.SystemUiState

@Composable
fun SystemScreen(
    state: SystemUiState,
    channelOpen: Boolean,
    onRefreshSnapshot: () -> Unit,
    onSetProfile: (String) -> Unit,
    onSetKeepAwake: (Boolean) -> Unit = {},
    onRefreshServices: (String) -> Unit,
    onControlService: (String, String) -> Unit,
    onPowerAction: (String) -> Unit,
    onSetClipboardEnabled: (Boolean) -> Unit,
    onPushClipboard: (String) -> Unit,
    onPullClipboard: ((String) -> Unit) -> Unit,
    onConnectClick: () -> Unit = {}
) {
    val clipboard = LocalClipboardManager.current
    var pendingPowerAction by remember { mutableStateOf<String?>(null) }

    LaunchedEffect(channelOpen) {
        if (channelOpen) {
            onRefreshSnapshot()
            onRefreshServices("")
        }
    }

    if (!channelOpen) {
        Box(modifier = Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
            Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(12.dp), modifier = Modifier.padding(24.dp)) {
                Text(
                    "Remote session is not active yet.",
                    color = MaterialTheme.colorScheme.onSurfaceVariant
                )
                Button(onClick = onConnectClick) { Text("Connect to Laptop") }
            }
        }
        return
    }

    LazyColumn(
        modifier = Modifier.fillMaxSize(),
        contentPadding = PaddingValues(12.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp)
    ) {
        state.errorMessage?.let { err ->
            item {
                Surface(color = MaterialTheme.colorScheme.errorContainer, shape = RoundedCornerShape(10.dp)) {
                    Text(err, modifier = Modifier.fillMaxWidth().padding(10.dp), style = MaterialTheme.typography.bodySmall)
                }
            }
        }

        // Telemetry Card
        item {
            val snap = state.snapshot
            Card(shape = RoundedCornerShape(14.dp), colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface)) {
                Column(modifier = Modifier.fillMaxWidth().padding(14.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                        Text("System Telemetry", style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.SemiBold)
                        IconButton(onClick = onRefreshSnapshot) { Icon(Icons.Default.Refresh, contentDescription = "Refresh") }
                    }
                    if (snap != null) {
                        Text("${snap.computerName} • ${snap.osVersion}", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        Text("User: ${snap.user} • Uptime: ${snap.uptimeSec / 3600}h ${(snap.uptimeSec % 3600) / 60}m", style = MaterialTheme.typography.labelSmall)
                        HorizontalDivider()
                        Text("CPU: ${"%.1f".format(snap.cpuPercent)}% (${snap.cpuCores} cores)")
                        LinearProgressIndicator(progress = { (snap.cpuPercent / 100.0).toFloat().coerceIn(0f, 1f) }, modifier = Modifier.fillMaxWidth())
                        Text("RAM: ${"%.1f".format(snap.ramPercent)}% (${formatByteSize(snap.ramUsedBytes)} / ${formatByteSize(snap.ramTotalBytes)})")
                        LinearProgressIndicator(progress = { (snap.ramPercent / 100.0).toFloat().coerceIn(0f, 1f) }, modifier = Modifier.fillMaxWidth())
                        Text("GPU: ${snap.gpuSummary}", style = MaterialTheme.typography.bodySmall)
                        if (snap.batteryPresent) {
                            Text("Battery: ${snap.batteryPercent}% ${if (snap.batteryCharging) "(Charging)" else if (snap.acPlugged) "(AC)" else ""}", style = MaterialTheme.typography.bodySmall)
                        }
                        Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                            listOf("low_power" to "Low", "balanced" to "Balanced", "high_detail" to "High").forEach { (id, label) ->
                                FilterChip(selected = snap.profile == id, onClick = { onSetProfile(id) }, label = { Text(label) })
                            }
                        }
                        Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                            Text("Keep Laptop Awake", style = MaterialTheme.typography.bodyMedium)
                            Switch(checked = snap.keepAwake, onCheckedChange = onSetKeepAwake)
                        }
                    } else {
                        LinearProgressIndicator(modifier = Modifier.fillMaxWidth())
                    }
                }
            }
        }

        // Power Management Card
        item {
            Card(shape = RoundedCornerShape(14.dp), colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface)) {
                Column(modifier = Modifier.fillMaxWidth().padding(14.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text("Power Management", style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.SemiBold)
                    Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        FilledTonalButton(onClick = { onPowerAction("lock") }, modifier = Modifier.weight(1f)) { Text("Lock") }
                        FilledTonalButton(onClick = { pendingPowerAction = "sleep" }, modifier = Modifier.weight(1f)) { Text("Sleep") }
                    }
                    Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        Button(onClick = { pendingPowerAction = "restart" }, modifier = Modifier.weight(1f)) { Text("Restart") }
                        Button(
                            onClick = { pendingPowerAction = "shutdown" },
                            colors = ButtonDefaults.buttonColors(containerColor = MaterialTheme.colorScheme.error),
                            modifier = Modifier.weight(1f)
                        ) { Text("Shutdown") }
                    }
                }
            }
        }

        // Clipboard Sync Card
        item {
            Card(shape = RoundedCornerShape(14.dp), colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface)) {
                Column(modifier = Modifier.fillMaxWidth().padding(14.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                        Text("Clipboard Sync", style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.SemiBold)
                        Switch(checked = state.clipboardEnabled, onCheckedChange = onSetClipboardEnabled)
                    }
                    state.lastClipboardStatus?.let {
                        Text(it, style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        OutlinedButton(
                            enabled = state.clipboardEnabled,
                            onClick = { clipboard.getText()?.text?.let(onPushClipboard) },
                            modifier = Modifier.weight(1f)
                        ) { Text("Send to PC") }
                        OutlinedButton(
                            enabled = state.clipboardEnabled,
                            onClick = { onPullClipboard { text -> clipboard.setText(AnnotatedString(text)) } },
                            modifier = Modifier.weight(1f)
                        ) { Text("Pull from PC") }
                    }
                }
            }
        }

        // Services Header
        item {
            Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                Text("Windows Services (${state.services.size})", style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.SemiBold)
                TextButton(onClick = { onRefreshServices("") }) { Text("Refresh") }
            }
        }

        items(state.services.take(40), key = { it.name }) { svc ->
            Card(shape = RoundedCornerShape(10.dp), colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface)) {
                Row(modifier = Modifier.fillMaxWidth().padding(12.dp), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                    Column(modifier = Modifier.weight(1f)) {
                        Text(svc.displayName.ifBlank { svc.name }, fontWeight = FontWeight.Medium)
                        Text("${svc.name} • ${svc.status}", style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                    if (svc.critical) {
                        Text("Protected", style = MaterialTheme.typography.labelSmall, color = Color(0xFFFBBF24))
                    } else if (svc.status == "Running") {
                        TextButton(onClick = { onControlService(svc.name, "restart") }) { Text("Restart") }
                    } else {
                        TextButton(onClick = { onControlService(svc.name, "start") }) { Text("Start") }
                    }
                }
            }
        }
    }

    pendingPowerAction?.let { act ->
        AlertDialog(
            onDismissRequest = { pendingPowerAction = null },
            title = { Text("Confirm Power Action") },
            text = { Text("Execute '$act' on the connected Windows laptop?") },
            confirmButton = {
                Button(
                    onClick = { pendingPowerAction = null; onPowerAction(act) },
                    colors = ButtonDefaults.buttonColors(containerColor = MaterialTheme.colorScheme.error)
                ) { Text("Confirm") }
            },
            dismissButton = { TextButton(onClick = { pendingPowerAction = null }) { Text("Cancel") } }
        )
    }
}
