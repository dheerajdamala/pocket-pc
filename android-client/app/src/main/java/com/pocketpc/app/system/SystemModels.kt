package com.pocketpc.app.system

import com.pocketpc.app.webrtc.WebRTCClient
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import org.json.JSONObject

data class SystemSnapshot(
    val cpuModel: String = "—",
    val cpuCores: Int = 0,
    val cpuPercent: Double = 0.0,
    val ramUsedBytes: Long = 0L,
    val ramTotalBytes: Long = 0L,
    val ramPercent: Double = 0.0,
    val gpuSummary: String = "—",
    val batteryPresent: Boolean = false,
    val batteryPercent: Int = 0,
    val batteryCharging: Boolean = false,
    val acPlugged: Boolean = false,
    val computerName: String = "—",
    val osVersion: String = "—",
    val uptimeSec: Long = 0L,
    val user: String = "—",
    val profile: String = "balanced",
    val keepAwake: Boolean = false
)

data class WinServiceItem(
    val name: String,
    val displayName: String,
    val status: String,
    val startType: String,
    val critical: Boolean
)

data class SystemUiState(
    val snapshot: SystemSnapshot? = null,
    val services: List<WinServiceItem> = emptyList(),
    val clipboardEnabled: Boolean = false,
    val lastClipboardStatus: String? = null,
    val loading: Boolean = false,
    val errorMessage: String? = null
)

class SystemRepository(
    private val webRTCClient: WebRTCClient,
    private val sessionIdProvider: () -> String?
) {
    private val _state = MutableStateFlow(SystemUiState())
    val state: StateFlow<SystemUiState> = _state.asStateFlow()

    private fun requireSessionId(): String =
        sessionIdProvider() ?: throw IllegalStateException("No active remote session")

    suspend fun refreshSnapshot() {
        _state.update { it.copy(loading = true, errorMessage = null) }
        try {
            val resp = webRTCClient.sendSystemRequest(requireSessionId(), "system_snapshot")
            if (!resp.optBoolean("ok")) throw IllegalStateException(resp.optString("error"))
            val d = resp.getJSONObject("data")
            val cpu = d.getJSONObject("cpu")
            val ram = d.getJSONObject("ram")
            val bat = d.getJSONObject("battery")
            val sys = d.getJSONObject("system")
            val gpus = d.optJSONArray("gpus")
            val gpuText = if (gpus != null && gpus.length() > 0) {
                gpus.getJSONObject(0).optString("name", "—")
            } else "None detected"

            _state.update {
                it.copy(
                    snapshot = SystemSnapshot(
                        cpuModel = cpu.optString("model", "—"),
                        cpuCores = cpu.optInt("cores", 0),
                        cpuPercent = cpu.optDouble("usage_percent", 0.0),
                        ramUsedBytes = ram.optLong("used_bytes", 0L),
                        ramTotalBytes = ram.optLong("total_bytes", 0L),
                        ramPercent = ram.optDouble("usage_percent", 0.0),
                        gpuSummary = gpuText,
                        batteryPresent = bat.optBoolean("present", false),
                        batteryPercent = bat.optInt("percent", 0),
                        batteryCharging = bat.optBoolean("charging", false),
                        acPlugged = bat.optBoolean("ac_plugged", false),
                        computerName = sys.optString("computer_name", "—"),
                        osVersion = sys.optString("os_version", "—"),
                        uptimeSec = sys.optLong("uptime_seconds", 0L),
                        user = sys.optString("user", "—"),
                        profile = d.optString("profile", "balanced"),
                        keepAwake = d.optBoolean("keep_awake", false)
                    ),
                    loading = false
                )
            }
        } catch (e: Exception) {
            _state.update { it.copy(loading = false, errorMessage = e.message) }
        }
    }

    suspend fun setProfile(profile: String) {
        try {
            webRTCClient.sendSystemRequest(requireSessionId(), "system_set_profile", JSONObject().put("profile", profile))
            refreshSnapshot()
        } catch (e: Exception) {
            _state.update { it.copy(errorMessage = e.message) }
        }
    }

    suspend fun setKeepAwake(enabled: Boolean) {
        try {
            val resp = webRTCClient.sendSystemRequest(
                requireSessionId(),
                "system_set_keep_awake",
                JSONObject().put("enabled", enabled)
            )
            if (resp.optBoolean("ok")) refreshSnapshot()
        } catch (e: Exception) {
            _state.update { it.copy(errorMessage = e.message) }
        }
    }

    suspend fun refreshServices(search: String = "") {
        try {
            val resp = webRTCClient.sendSystemRequest(requireSessionId(), "service_list", JSONObject().put("search", search))
            if (!resp.optBoolean("ok")) throw IllegalStateException(resp.optString("error"))
            val arr = resp.getJSONObject("data").optJSONArray("services")
            val list = buildList {
                if (arr != null) {
                    for (i in 0 until arr.length()) {
                        val o = arr.getJSONObject(i)
                        add(
                            WinServiceItem(
                                name = o.optString("name"),
                                displayName = o.optString("display_name"),
                                status = o.optString("status"),
                                startType = o.optString("start_type"),
                                critical = o.optBoolean("critical", false)
                            )
                        )
                    }
                }
            }
            _state.update { it.copy(services = list) }
        } catch (e: Exception) {
            _state.update { it.copy(errorMessage = e.message) }
        }
    }

    suspend fun controlService(name: String, action: String) {
        try {
            val resp = webRTCClient.sendSystemRequest(
                requireSessionId(),
                "service_control",
                JSONObject().apply {
                    put("name", name)
                    put("action", action)
                    put("confirm", true)
                }
            )
            if (!resp.optBoolean("ok")) throw IllegalStateException(resp.optString("error"))
            refreshServices()
        } catch (e: Exception) {
            _state.update { it.copy(errorMessage = e.message) }
        }
    }

    suspend fun powerAction(action: String) {
        try {
            val resp = webRTCClient.sendSystemRequest(
                requireSessionId(),
                "power_action",
                JSONObject().apply {
                    put("action", action)
                    put("confirm", true)
                    put("delay_sec", 0)
                }
            )
            if (!resp.optBoolean("ok")) throw IllegalStateException(resp.optString("error"))
        } catch (e: Exception) {
            _state.update { it.copy(errorMessage = e.message) }
        }
    }

    suspend fun setClipboardEnabled(enabled: Boolean) {
        try {
            val resp = webRTCClient.sendSystemRequest(
                requireSessionId(),
                "clipboard_set_enabled",
                JSONObject().put("enabled", enabled)
            )
            if (resp.optBoolean("ok")) {
                _state.update { it.copy(clipboardEnabled = enabled, lastClipboardStatus = if (enabled) "Enabled" else "Disabled") }
            }
        } catch (e: Exception) {
            _state.update { it.copy(errorMessage = e.message) }
        }
    }

    suspend fun pushClipboard(text: String) {
        try {
            val resp = webRTCClient.sendSystemRequest(
                requireSessionId(),
                "clipboard_set",
                JSONObject().put("text", text)
            )
            _state.update {
                it.copy(lastClipboardStatus = if (resp.optBoolean("ok")) "Sent to PC" else resp.optString("error"))
            }
        } catch (e: Exception) {
            _state.update { it.copy(errorMessage = e.message) }
        }
    }

    suspend fun pullClipboard(onText: (String) -> Unit) {
        try {
            val resp = webRTCClient.sendSystemRequest(requireSessionId(), "clipboard_get")
            if (!resp.optBoolean("ok")) throw IllegalStateException(resp.optString("error"))
            val text = resp.getJSONObject("data").optString("text", "")
            onText(text)
            _state.update { it.copy(lastClipboardStatus = "Pulled from PC") }
        } catch (e: Exception) {
            _state.update { it.copy(errorMessage = e.message) }
        }
    }
}
