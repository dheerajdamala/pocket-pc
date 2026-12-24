package com.pocketpc.app.files

import org.json.JSONObject

data class DriveItem(
    val letter: String,
    val path: String,
    val label: String,
    val driveType: String,
    val totalBytes: Long,
    val freeBytes: Long,
    val accessible: Boolean
) {
    companion object {
        fun fromJson(obj: JSONObject): DriveItem = DriveItem(
            letter = obj.optString("letter"),
            path = obj.optString("path"),
            label = obj.optString("label"),
            driveType = obj.optString("drive_type"),
            totalBytes = obj.optLong("total_bytes", 0L),
            freeBytes = obj.optLong("free_bytes", 0L),
            accessible = obj.optBoolean("accessible", false)
        )
    }
}

data class RemoteFileEntry(
    val name: String,
    val path: String,
    val isDir: Boolean,
    val size: Long,
    val extension: String,
    val modifiedEpochSec: Long,
    val hidden: Boolean
) {
    companion object {
        fun fromJson(obj: JSONObject): RemoteFileEntry = RemoteFileEntry(
            name = obj.optString("name"),
            path = obj.optString("path"),
            isDir = obj.optBoolean("is_dir", false),
            size = obj.optLong("size", 0L),
            extension = obj.optString("extension", ""),
            modifiedEpochSec = obj.optLong("modified", 0L),
            hidden = obj.optBoolean("hidden", false)
        )
    }
}

enum class FileSortField(val apiValue: String, val label: String) {
    NAME("name", "Name"),
    SIZE("size", "Size"),
    DATE("date", "Date"),
    TYPE("type", "Type")
}

enum class ClipboardMode { COPY, CUT }

data class FileClipboard(
    val mode: ClipboardMode,
    val paths: List<String>
)

data class TransferTask(
    val id: String,
    val filename: String,
    val direction: String, // "upload" | "download"
    val bytesTransferred: Long,
    val totalBytes: Long,
    val state: String, // "active", "completed", "cancelled", "failed"
    val etaSeconds: Long? = null,
    val error: String? = null
) {
    val progress: Float
        get() = if (totalBytes > 0) (bytesTransferred.toFloat() / totalBytes.toFloat()).coerceIn(0f, 1f) else 0f
}

fun formatByteSize(bytes: Long): String {
    if (bytes < 1024) return "$bytes B"
    val kb = bytes / 1024.0
    if (kb < 1024) return "${"%.1f".format(kb)} KB"
    val mb = kb / 1024.0
    if (mb < 1024) return "${"%.1f".format(mb)} MB"
    val gb = mb / 1024.0
    return "${"%.2f".format(gb)} GB"
}
