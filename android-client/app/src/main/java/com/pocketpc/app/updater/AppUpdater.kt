package com.pocketpc.app.updater

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import okhttp3.OkHttpClient
import okhttp3.Request
import org.json.JSONObject
import java.util.concurrent.TimeUnit

data class UpdateInfo(
    val currentVersion: String,
    val latestVersion: String,
    val updateAvailable: Boolean,
    val downloadUrl: String,
    val message: String
)

object AppUpdater {
    const val CURRENT_VERSION = "1.0.0"
    private const val RELEASES_API = "https://api.github.com/repos/dheerajdamala/pocket-pc/releases/latest"

    private val client = OkHttpClient.Builder()
        .connectTimeout(10, TimeUnit.SECONDS)
        .readTimeout(10, TimeUnit.SECONDS)
        .build()

    suspend fun checkForUpdates(): UpdateInfo = withContext(Dispatchers.IO) {
        val req = Request.Builder()
            .url(RELEASES_API)
            .header("User-Agent", "PocketPC-Android/$CURRENT_VERSION")
            .header("Accept", "application/vnd.github+json")
            .build()

        client.newCall(req).execute().use { resp ->
            if (resp.code == 404) {
                return@withContext UpdateInfo(
                    CURRENT_VERSION,
                    CURRENT_VERSION,
                    false,
                    "",
                    "You are on v$CURRENT_VERSION (no published releases yet)."
                )
            }
            if (!resp.isSuccessful) {
                return@withContext UpdateInfo(
                    CURRENT_VERSION,
                    CURRENT_VERSION,
                    false,
                    "",
                    "Update check failed (HTTP ${resp.code})."
                )
            }
            val body = resp.body?.string().orEmpty()
            val obj = JSONObject(body)
            val latest = obj.optString("tag_name", CURRENT_VERSION).removePrefix("v").trim()
            val htmlUrl = obj.optString("html_url", "")
            var apkUrl = htmlUrl
            val assets = obj.optJSONArray("assets")
            if (assets != null) {
                for (i in 0 until assets.length()) {
                    val a = assets.getJSONObject(i)
                    val name = a.optString("name", "").lowercase()
                    if (name.endsWith(".apk")) {
                        apkUrl = a.optString("browser_download_url", htmlUrl)
                        break
                    }
                }
            }
            val newer = isNewer(latest, CURRENT_VERSION)
            UpdateInfo(
                currentVersion = CURRENT_VERSION,
                latestVersion = latest,
                updateAvailable = newer,
                downloadUrl = apkUrl,
                message = if (newer) "Update available: v$latest" else "Up to date (v$CURRENT_VERSION)"
            )
        }
    }

    internal fun isNewer(latest: String, current: String): Boolean {
        val l = parseSemver(latest)
        val c = parseSemver(current)
        for (i in 0..2) {
            if (l[i] != c[i]) return l[i] > c[i]
        }
        return false
    }

    private fun parseSemver(v: String): IntArray {
        val clean = v.trim().removePrefix("v").substringBefore('-').substringBefore('+')
        val parts = clean.split('.')
        return IntArray(3) { i -> parts.getOrNull(i)?.toIntOrNull() ?: 0 }
    }
}
