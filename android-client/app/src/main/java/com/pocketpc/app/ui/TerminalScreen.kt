package com.pocketpc.app.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.pocketpc.app.terminal.TerminalUiState

@Composable
fun TerminalScreen(
    state: TerminalUiState,
    channelOpen: Boolean,
    onCreateTab: (String) -> Unit,
    onSelectTab: (String) -> Unit,
    onCloseTab: (String) -> Unit,
    onSendCommand: (String, Boolean) -> Unit,
    onInterrupt: () -> Unit,
    onClear: () -> Unit,
    onSetFontSize: (Float) -> Unit,
    onConnectClick: () -> Unit = {}
) {
    val clipboard = LocalClipboardManager.current
    var commandText by remember { mutableStateOf("") }
    var historyCursor by remember { mutableIntStateOf(-1) }
    val activeTab = state.tabs.firstOrNull { it.termId == state.activeTabId }
    val scrollState = rememberScrollState()

    LaunchedEffect(activeTab?.output?.length) {
        scrollState.animateScrollTo(scrollState.maxValue)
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

        // Tabs & Controls Header
        Surface(color = MaterialTheme.colorScheme.surface) {
            Column(modifier = Modifier.padding(horizontal = 8.dp, vertical = 6.dp)) {
                Row(
                    modifier = Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(6.dp)
                ) {
                    state.tabs.forEachIndexed { idx, tab ->
                        val selected = tab.termId == state.activeTabId
                        FilterChip(
                            selected = selected,
                            onClick = { onSelectTab(tab.termId) },
                            label = { Text("${tab.shell.uppercase()} ${idx + 1}") },
                            trailingIcon = {
                                IconButton(
                                    onClick = { onCloseTab(tab.termId) },
                                    modifier = Modifier.size(18.dp)
                                ) {
                                    Icon(Icons.Default.Close, contentDescription = "Close Tab", modifier = Modifier.size(14.dp))
                                }
                            }
                        )
                    }
                    AssistChip(onClick = { onCreateTab("powershell") }, label = { Text("+ PS") })
                    AssistChip(onClick = { onCreateTab("cmd") }, label = { Text("+ CMD") })
                }

                activeTab?.let { tab ->
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically
                    ) {
                        Text(
                            text = "${tab.shell} • ${tab.cwd.ifBlank { "ready" }}",
                            style = MaterialTheme.typography.labelSmall,
                            color = MaterialTheme.colorScheme.primary
                        )
                        Row {
                            IconButton(onClick = { onSetFontSize(state.fontSizeSp - 1f) }) {
                                Icon(Icons.Default.TextDecrease, contentDescription = "Smaller font", modifier = Modifier.size(18.dp))
                            }
                            IconButton(onClick = { onSetFontSize(state.fontSizeSp + 1f) }) {
                                Icon(Icons.Default.TextIncrease, contentDescription = "Larger font", modifier = Modifier.size(18.dp))
                            }
                            IconButton(onClick = { clipboard.setText(AnnotatedString(tab.output)) }) {
                                Icon(Icons.Default.ContentCopy, contentDescription = "Copy Output", modifier = Modifier.size(18.dp))
                            }
                            IconButton(onClick = onClear) {
                                Icon(Icons.Default.CleaningServices, contentDescription = "Clear", modifier = Modifier.size(18.dp))
                            }
                            IconButton(onClick = onInterrupt) {
                                Icon(Icons.Default.Stop, contentDescription = "Interrupt", tint = MaterialTheme.colorScheme.error, modifier = Modifier.size(18.dp))
                            }
                        }
                    }
                }
            }
        }

        state.errorMessage?.let { err ->
            Surface(color = MaterialTheme.colorScheme.errorContainer) {
                Text(err, modifier = Modifier.fillMaxWidth().padding(8.dp), style = MaterialTheme.typography.bodySmall)
            }
        }

        // Output Console
        Box(
            modifier = Modifier
                .weight(1f)
                .fillMaxWidth()
                .background(Color(0xFF070A0F))
                .padding(10.dp)
                .verticalScroll(scrollState)
        ) {
            if (activeTab == null) {
                Text(
                    "Tap + PS or + CMD to start a persistent Windows shell session.",
                    color = Color(0xFF6B7280),
                    fontFamily = FontFamily.Monospace
                )
            } else {
                Text(
                    text = activeTab.output.ifEmpty { "[session ready - enter a command below]" },
                    color = Color(0xFFD1FAE5),
                    fontFamily = FontFamily.Monospace,
                    fontSize = state.fontSizeSp.sp,
                    lineHeight = (state.fontSizeSp + 4f).sp
                )
            }
        }

        // Quick Shortcut Row
        if (activeTab != null) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .background(MaterialTheme.colorScheme.surface)
                    .horizontalScroll(rememberScrollState())
                    .padding(horizontal = 8.dp, vertical = 4.dp),
                horizontalArrangement = Arrangement.spacedBy(6.dp)
            ) {
                TermQuickChip("Ctrl+C") { onInterrupt() }
                TermQuickChip("▲ Hist") {
                    val hist = activeTab.history
                    if (hist.isNotEmpty()) {
                        historyCursor = if (historyCursor < 0) hist.lastIndex else (historyCursor - 1).coerceAtLeast(0)
                        commandText = hist[historyCursor]
                    }
                }
                TermQuickChip("▼ Hist") {
                    val hist = activeTab.history
                    if (historyCursor >= 0) {
                        historyCursor++
                        commandText = if (historyCursor >= hist.size) {
                            historyCursor = -1
                            ""
                        } else hist[historyCursor]
                    }
                }
                TermQuickChip("whoami") { onSendCommand("whoami", true) }
                TermQuickChip("ipconfig") { onSendCommand("ipconfig", true) }
                TermQuickChip("dir") { onSendCommand("dir", true) }
                TermQuickChip("tasklist") { onSendCommand("tasklist", true) }
            }

            // Command Input Bar
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .background(MaterialTheme.colorScheme.surfaceVariant)
                    .padding(horizontal = 8.dp, vertical = 6.dp),
                verticalAlignment = Alignment.CenterVertically
            ) {
                OutlinedTextField(
                    value = commandText,
                    onValueChange = { commandText = it },
                    placeholder = { Text("Enter command...") },
                    singleLine = true,
                    textStyle = LocalTextStyle.current.copy(fontFamily = FontFamily.Monospace),
                    keyboardOptions = KeyboardOptions(imeAction = ImeAction.Send),
                    keyboardActions = KeyboardActions(onSend = {
                        onSendCommand(commandText, true)
                        commandText = ""
                        historyCursor = -1
                    }),
                    modifier = Modifier.weight(1f)
                )
                Spacer(Modifier.width(6.dp))
                IconButton(onClick = {
                    onSendCommand(commandText, true)
                    commandText = ""
                    historyCursor = -1
                }) {
                    Icon(Icons.Default.Send, contentDescription = "Run")
                }
            }
        }
    }
}

@Composable
private fun TermQuickChip(label: String, onClick: () -> Unit) {
    FilledTonalButton(
        onClick = onClick,
        shape = RoundedCornerShape(6.dp),
        contentPadding = PaddingValues(horizontal = 10.dp, vertical = 2.dp),
        modifier = Modifier.height(30.dp)
    ) {
        Text(label, style = MaterialTheme.typography.labelSmall, fontFamily = FontFamily.Monospace)
    }
}
