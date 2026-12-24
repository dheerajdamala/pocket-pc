package com.pocketpc.app.terminal

import com.pocketpc.app.webrtc.WebRTCClient
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import org.json.JSONObject

data class TerminalTab(
    val termId: String,
    val shell: String, // "powershell" | "cmd"
    val cwd: String,
    val status: String = "running",
    val output: String = "",
    val history: List<String> = emptyList(),
    val historyIndex: Int = -1
)

data class TerminalUiState(
    val tabs: List<TerminalTab> = emptyList(),
    val activeTabId: String? = null,
    val fontSizeSp: Float = 13f,
    val errorMessage: String? = null,
    val busy: Boolean = false
)

class TerminalRepository(
    private val webRTCClient: WebRTCClient,
    private val sessionIdProvider: () -> String?,
    scope: CoroutineScope
) {
    private val _state = MutableStateFlow(TerminalUiState())
    val state: StateFlow<TerminalUiState> = _state.asStateFlow()

    init {
        scope.launch {
            webRTCClient.terminalOutput.collect { ev ->
                val termId = ev.optString("term_id")
                val data = ev.optString("data")
                if (termId.isNotEmpty() && data.isNotEmpty()) {
                    appendOutput(termId, data)
                }
            }
        }
    }

    private fun requireSessionId(): String =
        sessionIdProvider() ?: throw IllegalStateException("No active remote session")

    suspend fun createTab(shell: String = "powershell") {
        _state.update { it.copy(busy = true, errorMessage = null) }
        try {
            val resp = webRTCClient.sendTerminalRequest(
                requireSessionId(),
                "terminal_create",
                JSONObject().apply {
                    put("shell", shell)
                    put("cols", 120)
                    put("rows", 30)
                }
            )
            if (!resp.optBoolean("ok")) throw IllegalStateException(resp.optString("error"))
            val data = resp.getJSONObject("data")
            val tab = TerminalTab(
                termId = data.getString("term_id"),
                shell = data.optString("shell", shell),
                cwd = data.optString("cwd", ""),
                status = data.optString("status", "running")
            )
            _state.update { cur ->
                cur.copy(
                    tabs = cur.tabs + tab,
                    activeTabId = tab.termId,
                    busy = false
                )
            }
        } catch (e: Exception) {
            _state.update { it.copy(busy = false, errorMessage = e.message) }
        }
    }

    fun selectTab(termId: String) {
        _state.update { it.copy(activeTabId = termId) }
    }

    fun setFontSize(sp: Float) {
        _state.update { it.copy(fontSizeSp = sp.coerceIn(10f, 22f)) }
    }

    suspend fun sendCommand(command: String, addNewline: Boolean = true) {
        val tabId = _state.value.activeTabId ?: return
        val payload = if (addNewline) "$command\r\n" else command
        try {
            val resp = webRTCClient.sendTerminalRequest(
                requireSessionId(),
                "terminal_input",
                JSONObject().apply {
                    put("term_id", tabId)
                    put("data", payload)
                }
            )
            if (!resp.optBoolean("ok")) throw IllegalStateException(resp.optString("error"))
            if (addNewline && command.isNotBlank()) {
                _state.update { cur ->
                    cur.copy(tabs = cur.tabs.map { t ->
                        if (t.termId == tabId) {
                            t.copy(history = (t.history + command).takeLast(100), historyIndex = -1)
                        } else t
                    })
                }
            }
        } catch (e: Exception) {
            _state.update { it.copy(errorMessage = e.message) }
        }
    }

    suspend fun interruptActive() {
        val tabId = _state.value.activeTabId ?: return
        try {
            webRTCClient.sendTerminalRequest(
                requireSessionId(),
                "terminal_interrupt",
                JSONObject().put("term_id", tabId)
            )
        } catch (e: Exception) {
            _state.update { it.copy(errorMessage = e.message) }
        }
    }

    suspend fun closeTab(termId: String) {
        try {
            webRTCClient.sendTerminalRequest(
                requireSessionId(),
                "terminal_close",
                JSONObject().put("term_id", termId)
            )
        } catch (_: Exception) {}
        _state.update { cur ->
            val next = cur.tabs.filterNot { it.termId == termId }
            val nextActive = if (cur.activeTabId == termId) next.lastOrNull()?.termId else cur.activeTabId
            cur.copy(tabs = next, activeTabId = nextActive)
        }
    }

    fun clearActiveOutput() {
        val tabId = _state.value.activeTabId ?: return
        _state.update { cur ->
            cur.copy(tabs = cur.tabs.map { t ->
                if (t.termId == tabId) t.copy(output = "") else t
            })
        }
    }

    private fun appendOutput(termId: String, data: String) {
        _state.update { cur ->
            cur.copy(tabs = cur.tabs.map { t ->
                if (t.termId == termId) {
                    val combined = t.output + data
                    val trimmed = if (combined.length > 100_000) combined.takeLast(80_000) else combined
                    t.copy(output = trimmed)
                } else t
            })
        }
    }
}
