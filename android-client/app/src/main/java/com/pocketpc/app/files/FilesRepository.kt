package com.pocketpc.app.files

import android.content.ContentResolver
import android.net.Uri
import android.provider.OpenableColumns
import com.pocketpc.app.webrtc.WebRTCClient
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.withContext
import org.json.JSONObject
import java.security.MessageDigest
import java.util.Base64

data class FilesUiState(
    val drives: List<DriveItem> = emptyList(),
    val allowedRoots: List<String> = emptyList(),
    val currentPath: String? = null,
    val entries: List<RemoteFileEntry> = emptyList(),
    val freeBytes: Long = 0L,
    val hasMore: Boolean = false,
    val totalCount: Int = 0,
    val sortField: FileSortField = FileSortField.NAME,
    val sortDesc: Boolean = false,
    val showHidden: Boolean = false,
    val searchQuery: String = "",
    val selectedPaths: Set<String> = emptySet(),
    val clipboard: FileClipboard? = null,
    val transfers: List<TransferTask> = emptyList(),
    val loading: Boolean = false,
    val errorMessage: String? = null,
    val canGoBack: Boolean = false,
    val canGoForward: Boolean = false
)

class FilesRepository(
    private val webRTCClient: WebRTCClient,
    private val contentResolver: ContentResolver,
    private val sessionIdProvider: () -> String?
) {
    private val _state = MutableStateFlow(FilesUiState())
    val state: StateFlow<FilesUiState> = _state.asStateFlow()

    private val backStack = ArrayDeque<String>()
    private val forwardStack = ArrayDeque<String>()
    private val cancelledTransfers = mutableSetOf<String>()

    private fun requireSessionId(): String =
        sessionIdProvider() ?: throw IllegalStateException("No active remote session")

    suspend fun loadDrives() {
        _state.update { it.copy(loading = true, errorMessage = null) }
        try {
            val resp = webRTCClient.sendFileRequest(requireSessionId(), "list_drives")
            if (!resp.optBoolean("ok")) {
                throw IllegalStateException(resp.optString("error", "Failed to list drives"))
            }
            val data = resp.getJSONObject("data")
            val drivesArr = data.optJSONArray("drives")
            val drives = buildList {
                if (drivesArr != null) {
                    for (i in 0 until drivesArr.length()) {
                        add(DriveItem.fromJson(drivesArr.getJSONObject(i)))
                    }
                }
            }
            val rootsArr = data.optJSONArray("allowed_roots")
            val roots = buildList {
                if (rootsArr != null) {
                    for (i in 0 until rootsArr.length()) add(rootsArr.getString(i))
                }
            }
            _state.update {
                it.copy(
                    drives = drives,
                    allowedRoots = roots,
                    currentPath = null,
                    entries = emptyList(),
                    selectedPaths = emptySet(),
                    loading = false
                )
            }
        } catch (e: Exception) {
            _state.update { it.copy(loading = false, errorMessage = e.message) }
        }
    }

    suspend fun navigateTo(path: String, recordHistory: Boolean = true) {
        val prev = _state.value.currentPath
        if (recordHistory && prev != null && prev != path) {
            backStack.addLast(prev)
            forwardStack.clear()
        }
        loadDirectory(path, offset = 0, append = false)
    }

    suspend fun goBack() {
        val prev = backStack.removeLastOrNull() ?: return
        _state.value.currentPath?.let { forwardStack.addLast(it) }
        loadDirectory(prev, offset = 0, append = false)
    }

    suspend fun goForward() {
        val next = forwardStack.removeLastOrNull() ?: return
        _state.value.currentPath?.let { backStack.addLast(it) }
        loadDirectory(next, offset = 0, append = false)
    }

    suspend fun loadMore() {
        val cur = _state.value.currentPath ?: return
        if (!_state.value.hasMore || _state.value.loading) return
        loadDirectory(cur, offset = _state.value.entries.size, append = true)
    }

    suspend fun refresh() {
        val cur = _state.value.currentPath
        if (cur == null) loadDrives() else loadDirectory(cur, offset = 0, append = false)
    }

    private suspend fun loadDirectory(path: String, offset: Int, append: Boolean) {
        _state.update { it.copy(loading = true, errorMessage = null) }
        try {
            val st = _state.value
            val params = JSONObject().apply {
                put("path", path)
                put("offset", offset)
                put("limit", 200)
                put("sort_by", st.sortField.apiValue)
                put("sort_desc", st.sortDesc)
                put("show_hidden", st.showHidden)
            }
            val resp = webRTCClient.sendFileRequest(requireSessionId(), "list_directory", params)
            if (!resp.optBoolean("ok")) {
                throw IllegalStateException(resp.optString("error", "Access denied"))
            }
            val data = resp.getJSONObject("data")
            val arr = data.optJSONArray("entries")
            val fetched = buildList {
                if (arr != null) {
                    for (i in 0 until arr.length()) {
                        add(RemoteFileEntry.fromJson(arr.getJSONObject(i)))
                    }
                }
            }
            _state.update { cur ->
                cur.copy(
                    currentPath = data.optString("path", path),
                    entries = if (append) cur.entries + fetched else fetched,
                    freeBytes = data.optLong("free_bytes", 0L),
                    hasMore = data.optBoolean("has_more", false),
                    totalCount = data.optInt("total", fetched.size),
                    selectedPaths = emptySet(),
                    loading = false,
                    canGoBack = backStack.isNotEmpty(),
                    canGoForward = forwardStack.isNotEmpty()
                )
            }
        } catch (e: Exception) {
            _state.update {
                it.copy(
                    loading = false,
                    errorMessage = e.message,
                    canGoBack = backStack.isNotEmpty(),
                    canGoForward = forwardStack.isNotEmpty()
                )
            }
        }
    }

    suspend fun search(query: String) {
        val root = _state.value.currentPath ?: _state.value.allowedRoots.firstOrNull() ?: return
        _state.update { it.copy(searchQuery = query, loading = true, errorMessage = null) }
        if (query.isBlank()) {
            loadDirectory(root, 0, false)
            return
        }
        try {
            val params = JSONObject().apply {
                put("root", root)
                put("query", query)
                put("show_hidden", _state.value.showHidden)
                put("max_results", 100)
            }
            val resp = webRTCClient.sendFileRequest(requireSessionId(), "search_files", params)
            if (!resp.optBoolean("ok")) throw IllegalStateException(resp.optString("error"))
            val arr = resp.getJSONObject("data").optJSONArray("entries")
            val results = buildList {
                if (arr != null) {
                    for (i in 0 until arr.length()) add(RemoteFileEntry.fromJson(arr.getJSONObject(i)))
                }
            }
            _state.update { it.copy(entries = results, hasMore = false, totalCount = results.size, loading = false) }
        } catch (e: Exception) {
            _state.update { it.copy(loading = false, errorMessage = e.message) }
        }
    }

    suspend fun setSort(field: FileSortField) {
        _state.update { cur ->
            val desc = if (cur.sortField == field) !cur.sortDesc else false
            cur.copy(sortField = field, sortDesc = desc)
        }
        refresh()
    }

    suspend fun toggleShowHidden() {
        _state.update { it.copy(showHidden = !it.showHidden) }
        refresh()
    }

    fun toggleSelection(path: String) {
        _state.update { cur ->
            val next = cur.selectedPaths.toMutableSet()
            if (!next.add(path)) next.remove(path)
            cur.copy(selectedPaths = next)
        }
    }

    fun clearSelection() {
        _state.update { it.copy(selectedPaths = emptySet()) }
    }

    fun copyToClipboard(paths: List<String>, mode: ClipboardMode) {
        _state.update { it.copy(clipboard = FileClipboard(mode, paths), selectedPaths = emptySet()) }
    }

    suspend fun pasteClipboard() {
        val clip = _state.value.clipboard ?: return
        val targetDir = _state.value.currentPath ?: return
        val op = if (clip.mode == ClipboardMode.COPY) "copy" else "move"
        try {
            for (src in clip.paths) {
                val name = src.substringAfterLast('\\').substringAfterLast('/')
                val dst = if (targetDir.endsWith("\\")) "$targetDir$name" else "$targetDir\\$name"
                val resp = webRTCClient.sendFileRequest(
                    requireSessionId(),
                    op,
                    JSONObject().apply {
                        put("src", src)
                        put("dst", dst)
                        put("overwrite", false)
                    }
                )
                if (!resp.optBoolean("ok")) throw IllegalStateException(resp.optString("error"))
            }
            if (clip.mode == ClipboardMode.CUT) {
                _state.update { it.copy(clipboard = null) }
            }
            refresh()
        } catch (e: Exception) {
            _state.update { it.copy(errorMessage = e.message) }
        }
    }

    suspend fun createFolder(name: String) {
        val dir = _state.value.currentPath ?: return
        val full = if (dir.endsWith("\\")) "$dir$name" else "$dir\\$name"
        try {
            val resp = webRTCClient.sendFileRequest(
                requireSessionId(),
                "create_directory",
                JSONObject().put("path", full)
            )
            if (!resp.optBoolean("ok")) throw IllegalStateException(resp.optString("error"))
            refresh()
        } catch (e: Exception) {
            _state.update { it.copy(errorMessage = e.message) }
        }
    }

    suspend fun renameEntry(path: String, newName: String) {
        try {
            val resp = webRTCClient.sendFileRequest(
                requireSessionId(),
                "rename",
                JSONObject().apply {
                    put("path", path)
                    put("new_name", newName)
                }
            )
            if (!resp.optBoolean("ok")) throw IllegalStateException(resp.optString("error"))
            refresh()
        } catch (e: Exception) {
            _state.update { it.copy(errorMessage = e.message) }
        }
    }

    suspend fun deletePaths(paths: List<String>) {
        try {
            for (p in paths) {
                val resp = webRTCClient.sendFileRequest(
                    requireSessionId(),
                    "delete",
                    JSONObject().apply {
                        put("path", p)
                        put("confirm", true)
                    }
                )
                if (!resp.optBoolean("ok")) throw IllegalStateException(resp.optString("error"))
            }
            _state.update { it.copy(selectedPaths = emptySet()) }
            refresh()
        } catch (e: Exception) {
            _state.update { it.copy(errorMessage = e.message) }
        }
    }

    suspend fun uploadUri(uri: Uri) = withContext(Dispatchers.IO) {
        val targetDir = _state.value.currentPath ?: return@withContext
        val (filename, size) = queryUriMeta(uri)
        val sha256 = computeUriSha256(uri)
        val sid = requireSessionId()

        var transferId = ""
        try {
            val initResp = webRTCClient.sendFileRequest(
                sid,
                "upload_init",
                JSONObject().apply {
                    put("dir", targetDir)
                    put("filename", filename)
                    put("size", size)
                    put("sha256", sha256)
                    put("duplicate_policy", "rename")
                }
            )
            if (!initResp.optBoolean("ok")) throw IllegalStateException(initResp.optString("error"))
            val data = initResp.getJSONObject("data")
            transferId = data.getString("transfer_id")
            val chunkSize = data.optInt("chunk_size", 65536)

            upsertTransfer(TransferTask(transferId, filename, "upload", 0L, size, "active"))

            val startMs = System.currentTimeMillis()
            contentResolver.openInputStream(uri)?.use { input ->
                val buf = ByteArray(chunkSize)
                var offset = 0L
                while (true) {
                    if (cancelledTransfers.remove(transferId)) {
                        webRTCClient.sendFileRequest(sid, "transfer_cancel", JSONObject().put("transfer_id", transferId))
                        upsertTransfer(TransferTask(transferId, filename, "upload", offset, size, "cancelled"))
                        return@withContext
                    }
                    val n = input.read(buf)
                    if (n <= 0) break
                    val b64 = Base64.getEncoder().encodeToString(buf.copyOf(n))
                    val cResp = webRTCClient.sendFileRequest(
                        sid,
                        "upload_chunk",
                        JSONObject().apply {
                            put("transfer_id", transferId)
                            put("offset", offset)
                            put("data_b64", b64)
                        }
                    )
                    if (!cResp.optBoolean("ok")) throw IllegalStateException(cResp.optString("error"))
                    offset += n
                    val eta = estimateEtaSeconds(startMs, offset, size)
                    upsertTransfer(TransferTask(transferId, filename, "upload", offset, size, "active", eta))
                }
            } ?: throw IllegalStateException("Cannot open selected Android file")

            val compResp = webRTCClient.sendFileRequest(
                sid,
                "upload_complete",
                JSONObject().put("transfer_id", transferId)
            )
            if (!compResp.optBoolean("ok")) throw IllegalStateException(compResp.optString("error"))
            upsertTransfer(TransferTask(transferId, filename, "upload", size, size, "completed"))
            refresh()
        } catch (e: Exception) {
            if (transferId.isNotEmpty()) {
                upsertTransfer(TransferTask(transferId, filename, "upload", 0L, size, "failed", error = e.message))
            }
            _state.update { it.copy(errorMessage = "Upload failed: ${e.message}") }
        }
    }

    suspend fun downloadToUri(remotePath: String, destUri: Uri) = withContext(Dispatchers.IO) {
        val sid = requireSessionId()
        var transferId = ""
        var filename = remotePath.substringAfterLast('\\')
        var totalSize = 0L
        try {
            val initResp = webRTCClient.sendFileRequest(
                sid,
                "download_init",
                JSONObject().apply {
                    put("path", remotePath)
                    put("offset", 0L)
                }
            )
            if (!initResp.optBoolean("ok")) throw IllegalStateException(initResp.optString("error"))
            val data = initResp.getJSONObject("data")
            transferId = data.getString("transfer_id")
            filename = data.optString("filename", filename)
            totalSize = data.optLong("size", 0L)
            val expectedSha = data.optString("sha256", "")
            val chunkSize = data.optInt("chunk_size", 65536)

            upsertTransfer(TransferTask(transferId, filename, "download", 0L, totalSize, "active"))

            val digest = MessageDigest.getInstance("SHA-256")
            val startMs = System.currentTimeMillis()
            contentResolver.openOutputStream(destUri)?.use { out ->
                var offset = 0L
                while (true) {
                    if (cancelledTransfers.remove(transferId)) {
                        webRTCClient.sendFileRequest(sid, "transfer_cancel", JSONObject().put("transfer_id", transferId))
                        upsertTransfer(TransferTask(transferId, filename, "download", offset, totalSize, "cancelled"))
                        return@withContext
                    }
                    val cResp = webRTCClient.sendFileRequest(
                        sid,
                        "download_chunk",
                        JSONObject().apply {
                            put("transfer_id", transferId)
                            put("offset", offset)
                            put("length", chunkSize)
                        }
                    )
                    if (!cResp.optBoolean("ok")) throw IllegalStateException(cResp.optString("error"))
                    val cData = cResp.getJSONObject("data")
                    val bytes = Base64.getDecoder().decode(cData.getString("data_b64"))
                    if (bytes.isNotEmpty()) {
                        out.write(bytes)
                        digest.update(bytes)
                        offset += bytes.size
                    }
                    val eta = estimateEtaSeconds(startMs, offset, totalSize)
                    upsertTransfer(TransferTask(transferId, filename, "download", offset, totalSize, "active", eta))
                    if (cData.optBoolean("eof", false)) break
                }
                out.flush()
            } ?: throw IllegalStateException("Cannot open destination URI")

            val actualSha = digest.digest().joinToString("") { "%02x".format(it) }
            if (expectedSha.isNotEmpty() && actualSha != expectedSha) {
                throw IllegalStateException("SHA-256 integrity mismatch")
            }

            webRTCClient.sendFileRequest(sid, "download_complete", JSONObject().put("transfer_id", transferId))
            upsertTransfer(TransferTask(transferId, filename, "download", totalSize, totalSize, "completed"))
        } catch (e: Exception) {
            if (transferId.isNotEmpty()) {
                upsertTransfer(TransferTask(transferId, filename, "download", 0L, totalSize, "failed", error = e.message))
            }
            _state.update { it.copy(errorMessage = "Download failed: ${e.message}") }
        }
    }

    fun cancelTransfer(transferId: String) {
        cancelledTransfers.add(transferId)
    }

    private fun upsertTransfer(task: TransferTask) {
        _state.update { cur ->
            val list = cur.transfers.toMutableList()
            val idx = list.indexOfFirst { it.id == task.id }
            if (idx >= 0) list[idx] = task else list.add(0, task)
            cur.copy(transfers = list)
        }
    }

    private fun queryUriMeta(uri: Uri): Pair<String, Long> {
        var name = "upload_${System.currentTimeMillis()}"
        var size = 0L
        contentResolver.query(uri, null, null, null, null)?.use { cursor ->
            if (cursor.moveToFirst()) {
                val nameIdx = cursor.getColumnIndex(OpenableColumns.DISPLAY_NAME)
                val sizeIdx = cursor.getColumnIndex(OpenableColumns.SIZE)
                if (nameIdx >= 0) name = cursor.getString(nameIdx) ?: name
                if (sizeIdx >= 0) size = cursor.getLong(sizeIdx)
            }
        }
        return name to size
    }

    private fun computeUriSha256(uri: Uri): String {
        val digest = MessageDigest.getInstance("SHA-256")
        contentResolver.openInputStream(uri)?.use { input ->
            val buf = ByteArray(65536)
            while (true) {
                val n = input.read(buf)
                if (n <= 0) break
                digest.update(buf, 0, n)
            }
        }
        return digest.digest().joinToString("") { "%02x".format(it) }
    }

    private fun estimateEtaSeconds(startMs: Long, done: Long, total: Long): Long? {
        val elapsedSec = (System.currentTimeMillis() - startMs) / 1000.0
        if (elapsedSec < 0.5 || done <= 0 || total <= done) return null
        val rate = done / elapsedSec
        return ((total - done) / rate).toLong().coerceAtLeast(1L)
    }
}
