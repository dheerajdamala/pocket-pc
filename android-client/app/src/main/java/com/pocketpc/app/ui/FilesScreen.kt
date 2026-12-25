package com.pocketpc.app.ui

import android.net.Uri
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.automirrored.filled.ArrowForward
import androidx.compose.material.icons.filled.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.pocketpc.app.files.*
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

@Composable
fun FilesScreen(
    state: FilesUiState,
    filesChannelOpen: Boolean,
    onRefresh: () -> Unit,
    onLoadDrives: () -> Unit,
    onOpenPath: (String) -> Unit,
    onBack: () -> Unit,
    onForward: () -> Unit,
    onLoadMore: () -> Unit,
    onSearch: (String) -> Unit,
    onSort: (FileSortField) -> Unit,
    onToggleHidden: () -> Unit,
    onToggleSelect: (String) -> Unit,
    onClearSelect: () -> Unit,
    onCopySelected: (List<String>, ClipboardMode) -> Unit,
    onPaste: () -> Unit,
    onCreateFolder: (String) -> Unit,
    onRename: (String, String) -> Unit,
    onDelete: (List<String>) -> Unit,
    onUploadUris: (List<Uri>) -> Unit,
    onDownloadToUri: (String, Uri) -> Unit,
    onCancelTransfer: (String) -> Unit,
    onConnectClick: () -> Unit = {}
) {
    var showNewFolderDialog by remember { mutableStateOf(false) }
    var renameTarget by remember { mutableStateOf<RemoteFileEntry?>(null) }
    var deleteTargets by remember { mutableStateOf<List<String>?>(null) }
    var pendingDownloadPath by remember { mutableStateOf<String?>(null) }
    var searchText by remember { mutableStateOf(state.searchQuery) }
    var showSortMenu by remember { mutableStateOf(false) }
    var showTransfers by remember { mutableStateOf(false) }

    val uploadLauncher = rememberLauncherForActivityResult(
        ActivityResultContracts.OpenMultipleDocuments()
    ) { uris ->
        if (uris.isNotEmpty()) onUploadUris(uris)
    }

    val downloadLauncher = rememberLauncherForActivityResult(
        ActivityResultContracts.CreateDocument("*/*")
    ) { uri ->
        val remote = pendingDownloadPath
        pendingDownloadPath = null
        if (uri != null && remote != null) {
            onDownloadToUri(remote, uri)
        }
    }

    LaunchedEffect(filesChannelOpen) {
        if (filesChannelOpen && state.drives.isEmpty()) {
            onLoadDrives()
        }
    }

    Column(modifier = Modifier.fillMaxSize()) {
        if (!filesChannelOpen) {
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

        // Top Navigation & Actions Bar
        Surface(color = MaterialTheme.colorScheme.surface) {
            Column(modifier = Modifier.padding(horizontal = 12.dp, vertical = 8.dp)) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.SpaceBetween
                ) {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        IconButton(onClick = onLoadDrives) {
                            Icon(Icons.Default.Storage, contentDescription = "Drives")
                        }
                        IconButton(onClick = onBack, enabled = state.canGoBack) {
                            Icon(Icons.AutoMirrored.Filled.ArrowBack, contentDescription = "Back")
                        }
                        IconButton(onClick = onForward, enabled = state.canGoForward) {
                            Icon(Icons.AutoMirrored.Filled.ArrowForward, contentDescription = "Forward")
                        }
                    }

                    Row(verticalAlignment = Alignment.CenterVertically) {
                        if (state.clipboard != null && state.currentPath != null) {
                            IconButton(onClick = onPaste) {
                                Icon(Icons.Default.ContentPaste, contentDescription = "Paste")
                            }
                        }
                        if (state.currentPath != null) {
                            IconButton(onClick = { showNewFolderDialog = true }) {
                                Icon(Icons.Default.CreateNewFolder, contentDescription = "New Folder")
                            }
                            IconButton(onClick = { uploadLauncher.launch(arrayOf("*/*")) }) {
                                Icon(Icons.Default.UploadFile, contentDescription = "Upload")
                            }
                        }
                        Box {
                            IconButton(onClick = { showSortMenu = true }) {
                                Icon(Icons.Default.Sort, contentDescription = "Sort")
                            }
                            DropdownMenu(expanded = showSortMenu, onDismissRequest = { showSortMenu = false }) {
                                FileSortField.entries.forEach { field ->
                                    DropdownMenuItem(
                                        text = { Text("Sort by ${field.label}") },
                                        onClick = {
                                            showSortMenu = false
                                            onSort(field)
                                        }
                                    )
                                }
                                HorizontalDivider()
                                DropdownMenuItem(
                                    text = { Text(if (state.showHidden) "Hide Hidden Files" else "Show Hidden Files") },
                                    onClick = {
                                        showSortMenu = false
                                        onToggleHidden()
                                    }
                                )
                            }
                        }
                        IconButton(onClick = { showTransfers = !showTransfers }) {
                            BadgedBox(badge = {
                                val active = state.transfers.count { it.state == "active" }
                                if (active > 0) Badge { Text("$active") }
                            }) {
                                Icon(Icons.Default.SwapVert, contentDescription = "Transfers")
                            }
                        }
                        IconButton(onClick = onRefresh) {
                            Icon(Icons.Default.Refresh, contentDescription = "Refresh")
                        }
                    }
                }

                // Breadcrumb / Free Space + Search
                state.currentPath?.let { path ->
                    Text(
                        text = "$path  •  Free: ${formatByteSize(state.freeBytes)}",
                        style = MaterialTheme.typography.labelMedium,
                        color = MaterialTheme.colorScheme.primary,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis
                    )
                    Spacer(Modifier.height(6.dp))
                    OutlinedTextField(
                        value = searchText,
                        onValueChange = { searchText = it },
                        placeholder = { Text("Search files...") },
                        singleLine = true,
                        trailingIcon = {
                            IconButton(onClick = { onSearch(searchText) }) {
                                Icon(Icons.Default.Search, contentDescription = "Search")
                            }
                        },
                        modifier = Modifier.fillMaxWidth()
                    )
                }
            }
        }

        // Multi-select action bar
        if (state.selectedPaths.isNotEmpty()) {
            Surface(color = MaterialTheme.colorScheme.primaryContainer) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 12.dp, vertical = 6.dp),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically
                ) {
                    Text("${state.selectedPaths.size} selected", fontWeight = FontWeight.SemiBold)
                    Row {
                        TextButton(onClick = { onCopySelected(state.selectedPaths.toList(), ClipboardMode.COPY) }) {
                            Text("Copy")
                        }
                        TextButton(onClick = { onCopySelected(state.selectedPaths.toList(), ClipboardMode.CUT) }) {
                            Text("Cut")
                        }
                        TextButton(onClick = { deleteTargets = state.selectedPaths.toList() }) {
                            Text("Delete", color = MaterialTheme.colorScheme.error)
                        }
                        IconButton(onClick = onClearSelect) {
                            Icon(Icons.Default.Close, contentDescription = "Clear")
                        }
                    }
                }
            }
        }

        state.errorMessage?.let { err ->
            Surface(color = MaterialTheme.colorScheme.errorContainer) {
                Text(
                    text = err,
                    color = MaterialTheme.colorScheme.onErrorContainer,
                    style = MaterialTheme.typography.bodySmall,
                    modifier = Modifier.fillMaxWidth().padding(10.dp)
                )
            }
        }

        if (showTransfers && state.transfers.isNotEmpty()) {
            TransferQueueCard(state.transfers, onCancelTransfer)
        }

        if (state.loading) {
            LinearProgressIndicator(modifier = Modifier.fillMaxWidth())
        }

        // Main Content: Drives or Directory Entries
        if (state.currentPath == null) {
            LazyColumn(
                modifier = Modifier.fillMaxSize(),
                contentPadding = PaddingValues(12.dp),
                verticalArrangement = Arrangement.spacedBy(10.dp)
            ) {
                if (state.allowedRoots.isNotEmpty()) {
                    item {
                        Text("Authorized Folders", style = MaterialTheme.typography.titleSmall)
                    }
                    items(state.allowedRoots) { root ->
                        Card(
                            onClick = { onOpenPath(root) },
                            shape = RoundedCornerShape(12.dp),
                            colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface)
                        ) {
                            Row(
                                modifier = Modifier.fillMaxWidth().padding(14.dp),
                                verticalAlignment = Alignment.CenterVertically
                            ) {
                                Icon(Icons.Default.FolderSpecial, contentDescription = null, tint = MaterialTheme.colorScheme.primary)
                                Spacer(Modifier.width(12.dp))
                                Text(root, style = MaterialTheme.typography.bodyMedium)
                            }
                        }
                    }
                }

                item {
                    Text("Windows Drives", style = MaterialTheme.typography.titleSmall)
                }
                items(state.drives) { drive ->
                    DriveCard(drive) { onOpenPath(drive.path) }
                }
            }
        } else {
            LazyColumn(
                modifier = Modifier.fillMaxSize(),
                contentPadding = PaddingValues(8.dp),
                verticalArrangement = Arrangement.spacedBy(4.dp)
            ) {
                items(state.entries, key = { it.path }) { entry ->
                    FileRow(
                        entry = entry,
                        selected = state.selectedPaths.contains(entry.path),
                        onClick = {
                            if (state.selectedPaths.isNotEmpty()) {
                                onToggleSelect(entry.path)
                            } else if (entry.isDir) {
                                onOpenPath(entry.path)
                            } else {
                                pendingDownloadPath = entry.path
                                downloadLauncher.launch(entry.name)
                            }
                        },
                        onLongClick = { onToggleSelect(entry.path) },
                        onDownload = {
                            pendingDownloadPath = entry.path
                            downloadLauncher.launch(entry.name)
                        },
                        onRename = { renameTarget = entry },
                        onCopy = { onCopySelected(listOf(entry.path), ClipboardMode.COPY) },
                        onCut = { onCopySelected(listOf(entry.path), ClipboardMode.CUT) },
                        onDelete = { deleteTargets = listOf(entry.path) }
                    )
                }
                if (state.hasMore) {
                    item {
                        Box(modifier = Modifier.fillMaxWidth().padding(12.dp), contentAlignment = Alignment.Center) {
                            OutlinedButton(onClick = onLoadMore) {
                                Text("Load More (${state.entries.size}/${state.totalCount})")
                            }
                        }
                    }
                }
            }
        }
    }

    if (showNewFolderDialog) {
        TextInputDialog(
            title = "Create Folder",
            initial = "",
            label = "Folder Name",
            onDismiss = { showNewFolderDialog = false },
            onConfirm = {
                showNewFolderDialog = false
                onCreateFolder(it)
            }
        )
    }

    renameTarget?.let { target ->
        TextInputDialog(
            title = "Rename",
            initial = target.name,
            label = "New Name",
            onDismiss = { renameTarget = null },
            onConfirm = {
                renameTarget = null
                onRename(target.path, it)
            }
        )
    }

    deleteTargets?.let { targets ->
        AlertDialog(
            onDismissRequest = { deleteTargets = null },
            title = { Text("Confirm Delete") },
            text = { Text("Delete ${targets.size} selected item(s) permanently from Windows?") },
            confirmButton = {
                Button(
                    onClick = {
                        deleteTargets = null
                        onDelete(targets)
                    },
                    colors = ButtonDefaults.buttonColors(containerColor = MaterialTheme.colorScheme.error)
                ) {
                    Text("Delete")
                }
            },
            dismissButton = {
                TextButton(onClick = { deleteTargets = null }) { Text("Cancel") }
            }
        )
    }
}

@Composable
private fun DriveCard(drive: DriveItem, onClick: () -> Unit) {
    Card(
        onClick = onClick,
        shape = RoundedCornerShape(12.dp),
        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface)
    ) {
        Column(modifier = Modifier.fillMaxWidth().padding(14.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
                Text(
                    "${drive.letter}: ${drive.label.ifBlank { drive.driveType }}",
                    fontWeight = FontWeight.SemiBold
                )
                Text(
                    if (drive.accessible) "Authorized" else "Restricted",
                    style = MaterialTheme.typography.labelSmall,
                    color = if (drive.accessible) Color(0xFF4ADE80) else MaterialTheme.colorScheme.onSurfaceVariant
                )
            }
            val used = (drive.totalBytes - drive.freeBytes).coerceAtLeast(0L)
            val ratio = if (drive.totalBytes > 0) used.toFloat() / drive.totalBytes.toFloat() else 0f
            LinearProgressIndicator(progress = { ratio }, modifier = Modifier.fillMaxWidth())
            Text(
                "${formatByteSize(drive.freeBytes)} free of ${formatByteSize(drive.totalBytes)}",
                style = MaterialTheme.typography.labelSmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant
            )
        }
    }
}

@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun FileRow(
    entry: RemoteFileEntry,
    selected: Boolean,
    onClick: () -> Unit,
    onLongClick: () -> Unit,
    onDownload: () -> Unit,
    onRename: () -> Unit,
    onCopy: () -> Unit,
    onCut: () -> Unit,
    onDelete: () -> Unit
) {
    var menuExpanded by remember { mutableStateOf(false) }
    val dateStr = remember(entry.modifiedEpochSec) {
        SimpleDateFormat("yyyy-MM-dd HH:mm", Locale.getDefault())
            .format(Date(entry.modifiedEpochSec * 1000L))
    }

    Card(
        modifier = Modifier
            .fillMaxWidth()
            .combinedClickable(onClick = onClick, onLongClick = onLongClick),
        colors = CardDefaults.cardColors(
            containerColor = if (selected) MaterialTheme.colorScheme.primaryContainer else MaterialTheme.colorScheme.surface
        ),
        shape = RoundedCornerShape(10.dp)
    ) {
        Row(
            modifier = Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 10.dp),
            verticalAlignment = Alignment.CenterVertically
        ) {
            Icon(
                if (entry.isDir) Icons.Default.Folder else Icons.Default.InsertDriveFile,
                contentDescription = null,
                tint = if (entry.isDir) Color(0xFFFBBF24) else MaterialTheme.colorScheme.primary
            )
            Spacer(Modifier.width(12.dp))
            Column(modifier = Modifier.weight(1f)) {
                Text(entry.name, maxLines = 1, overflow = TextOverflow.Ellipsis, fontWeight = FontWeight.Medium)
                val meta = if (entry.isDir) dateStr else "${formatByteSize(entry.size)}  •  $dateStr"
                Text(meta, style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
            Box {
                IconButton(onClick = { menuExpanded = true }) {
                    Icon(Icons.Default.MoreVert, contentDescription = "Options")
                }
                DropdownMenu(expanded = menuExpanded, onDismissRequest = { menuExpanded = false }) {
                    if (!entry.isDir) {
                        DropdownMenuItem(text = { Text("Download") }, onClick = { menuExpanded = false; onDownload() })
                    }
                    DropdownMenuItem(text = { Text("Rename") }, onClick = { menuExpanded = false; onRename() })
                    DropdownMenuItem(text = { Text("Copy") }, onClick = { menuExpanded = false; onCopy() })
                    DropdownMenuItem(text = { Text("Cut") }, onClick = { menuExpanded = false; onCut() })
                    DropdownMenuItem(text = { Text("Delete") }, onClick = { menuExpanded = false; onDelete() })
                }
            }
        }
    }
}

@Composable
private fun TransferQueueCard(transfers: List<TransferTask>, onCancel: (String) -> Unit) {
    Card(
        modifier = Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 6.dp),
        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surfaceVariant)
    ) {
        Column(modifier = Modifier.padding(10.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Text("Transfers", style = MaterialTheme.typography.labelLarge, fontWeight = FontWeight.SemiBold)
            transfers.take(4).forEach { t ->
                Column {
                    Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
                        Text("${t.direction.uppercase()}: ${t.filename}", style = MaterialTheme.typography.labelMedium, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f))
                        if (t.state == "active") {
                            TextButton(onClick = { onCancel(t.id) }, contentPadding = PaddingValues(0.dp)) {
                                Text("Cancel", style = MaterialTheme.typography.labelSmall)
                            }
                        } else {
                            Text(t.state, style = MaterialTheme.typography.labelSmall)
                        }
                    }
                    LinearProgressIndicator(progress = { t.progress }, modifier = Modifier.fillMaxWidth())
                    val etaText = t.etaSeconds?.let { " • ~${it}s left" } ?: ""
                    Text("${formatByteSize(t.bytesTransferred)} / ${formatByteSize(t.totalBytes)}$etaText", style = MaterialTheme.typography.labelSmall)
                }
            }
        }
    }
}

@Composable
private fun TextInputDialog(
    title: String,
    initial: String,
    label: String,
    onDismiss: () -> Unit,
    onConfirm: (String) -> Unit
) {
    var value by remember { mutableStateOf(initial) }
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(title) },
        text = {
            OutlinedTextField(
                value = value,
                onValueChange = { value = it },
                label = { Text(label) },
                singleLine = true,
                modifier = Modifier.fillMaxWidth()
            )
        },
        confirmButton = {
            Button(onClick = { onConfirm(value.trim()) }, enabled = value.isNotBlank()) {
                Text("OK")
            }
        },
        dismissButton = {
            TextButton(onClick = onDismiss) { Text("Cancel") }
        }
    )
}
