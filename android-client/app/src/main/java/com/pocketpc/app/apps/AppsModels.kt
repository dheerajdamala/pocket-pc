package com.pocketpc.app.apps

import com.pocketpc.app.webrtc.WebRTCClient
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import org.json.JSONArray
import org.json.JSONObject

data class ProcessItem(
    val pid: Int,
    val name: String,
    val cpuSeconds: Double,
    val memoryBytes: Long,
    val path: String,
    val windowTitle: String,
    val status: String,
    val critical: Boolean
) {
    companion object {
        fun fromJson(obj: JSONObject): ProcessItem = ProcessItem(
            pid = obj.optInt("pid"),
            name = obj.optString("name"),
            cpuSeconds = obj.optDouble("cpu_seconds", 0.0),
            memoryBytes = obj.optLong("memory_bytes", 0L),
            path = obj.optString("path", ""),
            windowTitle = obj.optString("window_title", ""),
            status = obj.optString("status", "unknown"),
            critical = obj.optBoolean("critical", false)
        )
    }
}

data class AppItem(
    val name: String,
    val pid: Int,
    val windowTitle: String,
    val path: String,
    val running: Boolean,
    val memoryBytes: Long,
    val cpuSeconds: Double
) {
    companion object {
        fun fromJson(obj: JSONObject): AppItem = AppItem(
            name = obj.optString("name"),
            pid = obj.optInt("pid", 0),
            windowTitle = obj.optString("window_title", ""),
            path = obj.optString("path", ""),
            running = obj.optBoolean("running", false),
            memoryBytes = obj.optLong("memory_bytes", 0L),
            cpuSeconds = obj.optDouble("cpu_seconds", 0.0)
        )
    }
}

data class AppsUiState(
    val runningApps: List<AppItem> = emptyList(),
    val installedApps: List<AppItem> = emptyList(),
    val processes: List<ProcessItem> = emptyList(),
    val searchQuery: String = "",
    val sortBy: String = "memory",
    val loading: Boolean = false,
    val errorMessage: String? = null
)

class AppsRepository(
    private val webRTCClient: WebRTCClient,
    private val sessionIdProvider: () -> String?
) {
    private val _state = MutableStateFlow(AppsUiState())
    val state: StateFlow<AppsUiState> = _state.asStateFlow()

    private fun requireSessionId(): String =
        sessionIdProvider() ?: throw IllegalStateException("No active remote session")

    suspend fun refreshProcesses(search: String = _state.value.searchQuery, sortBy: String = _state.value.sortBy) {
        _state.update { it.copy(loading = true, errorMessage = null, searchQuery = search, sortBy = sortBy) }
        try {
            val resp = webRTCClient.sendAppsRequest(
                requireSessionId(),
                "process_list",
                JSONObject().apply {
                    put("search", search)
                    put("sort_by", sortBy)
                    put("sort_desc", true)
                }
            )
            if (!resp.optBoolean("ok")) throw IllegalStateException(resp.optString("error"))
            val arr = resp.getJSONObject("data").optJSONArray("processes")
            val list = buildList {
                if (arr != null) {
                    for (i in 0 until arr.length()) add(ProcessItem.fromJson(arr.getJSONObject(i)))
                }
            }
            _state.update { it.copy(processes = list, loading = false) }
        } catch (e: Exception) {
            _state.update { it.copy(loading = false, errorMessage = e.message) }
        }
    }

    suspend fun refreshApps(includeInstalled: Boolean = true, search: String = _state.value.searchQuery) {
        _state.update { it.copy(loading = true, errorMessage = null, searchQuery = search) }
        try {
            val resp = webRTCClient.sendAppsRequest(
                requireSessionId(),
                "application_list",
                JSONObject().apply {
                    put("running_only", !includeInstalled)
                    put("include_installed", includeInstalled)
                    put("search", search)
                }
            )
            if (!resp.optBoolean("ok")) throw IllegalStateException(resp.optString("error"))
            val arr = resp.getJSONObject("data").optJSONArray("applications")
            val all = buildList {
                if (arr != null) {
                    for (i in 0 until arr.length()) add(AppItem.fromJson(arr.getJSONObject(i)))
                }
            }
            _state.update {
                it.copy(
                    runningApps = all.filter { a -> a.running },
                    installedApps = if (includeInstalled) all.filter { a -> !a.running } else it.installedApps,
                    loading = false
                )
            }
        } catch (e: Exception) {
            _state.update { it.copy(loading = false, errorMessage = e.message) }
        }
    }

    suspend fun launchApp(target: String, args: List<String> = emptyList()) {
        try {
            val resp = webRTCClient.sendAppsRequest(
                requireSessionId(),
                "application_launch",
                JSONObject().apply {
                    put("target", target)
                    put("args", JSONArray(args))
                }
            )
            if (!resp.optBoolean("ok")) throw IllegalStateException(resp.optString("error"))
            refreshApps(includeInstalled = false)
        } catch (e: Exception) {
            _state.update { it.copy(errorMessage = e.message) }
        }
    }

    suspend fun windowAction(pid: Int, action: String) {
        val op = when (action) {
            "minimize" -> "application_minimize"
            "maximize" -> "application_maximize"
            "focus" -> "application_focus"
            "close" -> "application_close"
            else -> return
        }
        try {
            val params = JSONObject().apply {
                put("pid", pid)
                if (action == "close") put("confirm", true)
            }
            val resp = webRTCClient.sendAppsRequest(requireSessionId(), op, params)
            if (!resp.optBoolean("ok")) throw IllegalStateException(resp.optString("error"))
            if (action == "close") refreshApps(includeInstalled = false)
        } catch (e: Exception) {
            _state.update { it.copy(errorMessage = e.message) }
        }
    }

    suspend fun terminateProcess(pid: Int) {
        try {
            val resp = webRTCClient.sendAppsRequest(
                requireSessionId(),
                "process_terminate",
                JSONObject().apply {
                    put("pid", pid)
                    put("confirm", true)
                }
            )
            if (!resp.optBoolean("ok")) throw IllegalStateException(resp.optString("error"))
            refreshProcesses()
        } catch (e: Exception) {
            _state.update { it.copy(errorMessage = e.message) }
        }
    }
}
