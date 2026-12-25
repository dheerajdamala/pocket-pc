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
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.pocketpc.app.apps.AppItem
import com.pocketpc.app.apps.AppsUiState
import com.pocketpc.app.apps.ProcessItem
import com.pocketpc.app.files.formatByteSize

@Composable
fun AppsScreen(
    state: AppsUiState,
    channelOpen: Boolean,
    onRefreshApps: (Boolean, String) -> Unit,
    onRefreshProcesses: (String, String) -> Unit,
    onLaunchApp: (String) -> Unit,
    onWindowAction: (Int, String) -> Unit,
    onTerminateProcess: (Int) -> Unit,
    onConnectClick: () -> Unit = {}
) {
    var selectedSection by remember { mutableIntStateOf(0) } // 0=Running, 1=Installed, 2=Processes
    var searchText by remember { mutableStateOf(state.searchQuery) }
    var showLaunchDialog by remember { mutableStateOf(false) }
    var terminateTarget by remember { mutableStateOf<ProcessItem?>(null) }

    LaunchedEffect(channelOpen) {
        if (channelOpen) {
            onRefreshApps(true, "")
            onRefreshProcesses("", "memory")
        }
    }

    Column(modifier = Modifier.fillMaxSize()) {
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

        TabRow(selectedTabIndex = selectedSection) {
            Tab(selected = selectedSection == 0, onClick = { selectedSection = 0 }, text = { Text("Running (${state.runningApps.size})") })
            Tab(selected = selectedSection == 1, onClick = { selectedSection = 1 }, text = { Text("Installed") })
            Tab(selected = selectedSection == 2, onClick = { selectedSection = 2 }, text = { Text("Processes (${state.processes.size})") })
        }

        Row(
            modifier = Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 8.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp)
        ) {
            OutlinedTextField(
                value = searchText,
                onValueChange = { searchText = it },
                placeholder = { Text("Search...") },
                singleLine = true,
                modifier = Modifier.weight(1f)
            )
            IconButton(onClick = {
                if (selectedSection == 2) onRefreshProcesses(searchText, state.sortBy)
                else onRefreshApps(selectedSection == 1, searchText)
            }) {
                Icon(Icons.Default.Refresh, contentDescription = "Refresh")
            }
            IconButton(onClick = { showLaunchDialog = true }) {
                Icon(Icons.Default.PlayArrow, contentDescription = "Launch App")
            }
        }

        state.errorMessage?.let { err ->
            Surface(color = MaterialTheme.colorScheme.errorContainer) {
                Text(err, modifier = Modifier.fillMaxWidth().padding(10.dp), style = MaterialTheme.typography.bodySmall)
            }
        }

        if (state.loading) {
            LinearProgressIndicator(modifier = Modifier.fillMaxWidth())
        }

        when (selectedSection) {
            0 -> LazyColumn(
                modifier = Modifier.fillMaxSize(),
                contentPadding = PaddingValues(10.dp),
                verticalArrangement = Arrangement.spacedBy(6.dp)
            ) {
                items(state.runningApps) { app ->
                    RunningAppCard(app, onWindowAction)
                }
            }
            1 -> LazyColumn(
                modifier = Modifier.fillMaxSize(),
                contentPadding = PaddingValues(10.dp),
                verticalArrangement = Arrangement.spacedBy(6.dp)
            ) {
                items(state.installedApps) { app ->
                    Card(
                        shape = RoundedCornerShape(10.dp),
                        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface)
                    ) {
                        Row(
                            modifier = Modifier.fillMaxWidth().padding(12.dp),
                            horizontalArrangement = Arrangement.SpaceBetween,
                            verticalAlignment = Alignment.CenterVertically
                        ) {
                            Column(modifier = Modifier.weight(1f)) {
                                Text(app.name, fontWeight = FontWeight.Medium, maxLines = 1, overflow = TextOverflow.Ellipsis)
                                if (app.path.isNotBlank()) {
                                    Text(app.path, style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1, overflow = TextOverflow.Ellipsis)
                                }
                            }
                            TextButton(onClick = { onLaunchApp(app.name) }) { Text("Launch") }
                        }
                    }
                }
            }
            2 -> LazyColumn(
                modifier = Modifier.fillMaxSize(),
                contentPadding = PaddingValues(10.dp),
                verticalArrangement = Arrangement.spacedBy(6.dp)
            ) {
                items(state.processes, key = { it.pid }) { proc ->
                    Card(
                        shape = RoundedCornerShape(10.dp),
                        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface)
                    ) {
                        Row(
                            modifier = Modifier.fillMaxWidth().padding(12.dp),
                            horizontalArrangement = Arrangement.SpaceBetween,
                            verticalAlignment = Alignment.CenterVertically
                        ) {
                            Column(modifier = Modifier.weight(1f)) {
                                Text("${proc.name} (PID ${proc.pid})", fontWeight = FontWeight.Medium, maxLines = 1, overflow = TextOverflow.Ellipsis)
                                Text(
                                    "RAM: ${formatByteSize(proc.memoryBytes)} • CPU: ${"%.1f".format(proc.cpuSeconds)}s • ${proc.status}",
                                    style = MaterialTheme.typography.labelSmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant
                                )
                            }
                            if (proc.critical) {
                                Text("System", style = MaterialTheme.typography.labelSmall, color = Color(0xFFFBBF24))
                            } else {
                                TextButton(onClick = { terminateTarget = proc }) {
                                    Text("End", color = MaterialTheme.colorScheme.error)
                                }
                            }
                        }
                    }
                }
            }
        }
    }

    if (showLaunchDialog) {
        var target by remember { mutableStateOf("") }
        AlertDialog(
            onDismissRequest = { showLaunchDialog = false },
            title = { Text("Launch Application") },
            text = {
                OutlinedTextField(
                    value = target,
                    onValueChange = { target = it },
                    label = { Text("Executable or command (e.g. notepad.exe)") },
                    singleLine = true,
                    modifier = Modifier.fillMaxWidth()
                )
            },
            confirmButton = {
                Button(onClick = { showLaunchDialog = false; onLaunchApp(target.trim()) }, enabled = target.isNotBlank()) {
                    Text("Launch")
                }
            },
            dismissButton = {
                TextButton(onClick = { showLaunchDialog = false }) { Text("Cancel") }
            }
        )
    }

    terminateTarget?.let { proc ->
        AlertDialog(
            onDismissRequest = { terminateTarget = null },
            title = { Text("Terminate Process") },
            text = { Text("Force terminate ${proc.name} (PID ${proc.pid})?") },
            confirmButton = {
                Button(
                    onClick = { terminateTarget = null; onTerminateProcess(proc.pid) },
                    colors = ButtonDefaults.buttonColors(containerColor = MaterialTheme.colorScheme.error)
                ) { Text("Terminate") }
            },
            dismissButton = {
                TextButton(onClick = { terminateTarget = null }) { Text("Cancel") }
            }
        )
    }
}

@Composable
private fun RunningAppCard(app: AppItem, onWindowAction: (Int, String) -> Unit) {
    Card(
        shape = RoundedCornerShape(10.dp),
        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface)
    ) {
        Column(modifier = Modifier.fillMaxWidth().padding(12.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            Text(app.windowTitle.ifBlank { app.name }, fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis)
            Text("${app.name} • PID ${app.pid} • ${formatByteSize(app.memoryBytes)}", style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                TextButton(onClick = { onWindowAction(app.pid, "focus") }) { Text("Focus") }
                TextButton(onClick = { onWindowAction(app.pid, "minimize") }) { Text("Min") }
                TextButton(onClick = { onWindowAction(app.pid, "maximize") }) { Text("Max") }
                TextButton(onClick = { onWindowAction(app.pid, "close") }) { Text("Close", color = MaterialTheme.colorScheme.error) }
            }
        }
    }
}
