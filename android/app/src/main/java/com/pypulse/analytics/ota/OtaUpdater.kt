package com.pypulse.analytics.ota

import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Build
import android.provider.Settings
import android.util.Base64
import androidx.core.content.FileProvider
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.withContext
import org.json.JSONObject
import java.io.File
import java.io.FileInputStream
import java.io.FileOutputStream
import java.net.HttpURLConnection
import java.net.URL
import java.security.MessageDigest

const val DEFAULT_OTA_MANIFEST_URL =
    "https://raw.githubusercontent.com/eeonmnagod/pypulse-analytics-ai/releases/ota/manifest.json"
const val DEFAULT_OTA_API_FALLBACK_URL =
    "https://api.github.com/repos/eeonmnagod/pypulse-analytics-ai/contents/ota/manifest.json?ref=releases"

data class OtaAsset(
    val version: String,
    val versionCode: Int,
    val fileName: String,
    val url: String,
    val sizeBytes: Long,
    val sha256: String,
    val notes: String
)

data class OtaState(
    val status: String = "idle", // idle, checking, up_to_date, available, downloading, ready, error
    val currentVersion: String = "1.1.0",
    val currentVersionCode: Int = 2,
    val latest: OtaAsset? = null,
    val downloadedBytes: Long = 0L,
    val totalBytes: Long = 0L,
    val percent: Int = 0,
    val apkPath: String? = null,
    val message: String? = null,
    val error: String? = null,
    val autoCheck: Boolean = true,
    val autoDownload: Boolean = false,
    val manifestUrl: String = DEFAULT_OTA_MANIFEST_URL
)

object OtaUpdater {
    fun parseAndroidAssetFromManifest(rawJson: String): OtaAsset {
        val root = JSONObject(rawJson)
        val platforms = root.getJSONObject("platforms")
        val androidObj = platforms.getJSONObject("android")
        return OtaAsset(
            version = androidObj.getString("version"),
            versionCode = androidObj.getInt("versionCode"),
            fileName = androidObj.optString("fileName", "PyPulseAnalyticsAI-android.apk"),
            url = androidObj.getString("url"),
            sizeBytes = androidObj.optLong("sizeBytes", 0L),
            sha256 = androidObj.optString("sha256", ""),
            notes = androidObj.optString("notes", "")
        )
    }

    fun computeSha256(file: File): String {
        val digest = MessageDigest.getInstance("SHA-256")
        FileInputStream(file).use { input ->
            val buf = ByteArray(64 * 1024)
            while (true) {
                val n = input.read(buf)
                if (n <= 0) break
                digest.update(buf, 0, n)
            }
        }
        return digest.digest().joinToString("") { "%02x".format(it) }
    }

    fun getInstalledVersion(context: Context): Pair<String, Int> {
        return runCatching {
            val info = context.packageManager.getPackageInfo(context.packageName, 0)
            val name = info.versionName ?: "1.1.0"
            val code = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
                info.longVersionCode.toInt()
            } else {
                @Suppress("DEPRECATION")
                info.versionCode
            }
            name to code
        }.getOrDefault("1.1.0" to 2)
    }

    suspend fun fetchLatestAsset(manifestUrl: String = DEFAULT_OTA_MANIFEST_URL): Result<OtaAsset> =
        withContext(Dispatchers.IO) {
            runCatching {
                val sep = if (manifestUrl.contains('?')) '&' else '?'
                val bustedUrl = "$manifestUrl${sep}t=${System.currentTimeMillis()}"
                val rawAttempt = runCatching {
                    val conn = openRedirected(bustedUrl)
                    if (conn.responseCode !in 200..299) {
                        error("HTTP ${conn.responseCode}")
                    }
                    conn.inputStream.bufferedReader().readText()
                }
                val jsonText = if (rawAttempt.isSuccess) {
                    rawAttempt.getOrThrow()
                } else if (manifestUrl == DEFAULT_OTA_MANIFEST_URL) {
                    val apiConn = openRedirected(DEFAULT_OTA_API_FALLBACK_URL, acceptGitHub = true)
                    if (apiConn.responseCode !in 200..299) {
                        error("GitHub OTA API returned HTTP ${apiConn.responseCode}")
                    }
                    val apiObj = JSONObject(apiConn.inputStream.bufferedReader().readText())
                    val b64 = apiObj.getString("content").replace("\n", "")
                    String(Base64.decode(b64, Base64.DEFAULT), Charsets.UTF_8)
                } else {
                    throw rawAttempt.exceptionOrNull() ?: IllegalStateException("Manifest fetch failed")
                }
                parseAndroidAssetFromManifest(jsonText)
            }
        }

    suspend fun downloadAndVerifyApk(
        context: Context,
        asset: OtaAsset,
        onProgress: (downloaded: Long, total: Long, percent: Int) -> Unit
    ): Result<File> = withContext(Dispatchers.IO) {
        runCatching {
            val dir = File(context.cacheDir, "updates").apply { mkdirs() }
            val safeName = asset.fileName.replace(Regex("[^A-Za-z0-9._-]"), "_")
            val finalFile = File(dir, safeName)
            val partFile = File(dir, "$safeName.part")

            val conn = openRedirected(asset.url)
            val status = conn.responseCode
            if (status !in 200..299) {
                error("APK download failed with HTTP $status")
            }

            val total = if (conn.contentLengthLong > 0) conn.contentLengthLong else asset.sizeBytes
            val digest = MessageDigest.getInstance("SHA-256")
            val buf = ByteArray(64 * 1024)
            var downloaded = 0L
            var lastEmit = 0L

            conn.inputStream.use { input ->
                FileOutputStream(partFile, false).use { output ->
                    while (true) {
                        currentCoroutineContext().ensureActive()
                        val n = input.read(buf)
                        if (n == -1) break
                        output.write(buf, 0, n)
                        digest.update(buf, 0, n)
                        downloaded += n
                        val now = System.currentTimeMillis()
                        if (now - lastEmit > 200L) {
                            lastEmit = now
                            val pct = if (total > 0) ((downloaded * 100) / total).toInt().coerceIn(0, 100) else 0
                            onProgress(downloaded, total, pct)
                        }
                    }
                }
            }

            val actualSha = digest.digest().joinToString("") { "%02x".format(it) }
            if (asset.sha256.isNotBlank() && !actualSha.equals(asset.sha256.trim(), ignoreCase = true)) {
                partFile.delete()
                error("SHA-256 mismatch: expected ${asset.sha256}, got $actualSha")
            }

            if (finalFile.exists()) finalFile.delete()
            if (!partFile.renameTo(finalFile)) {
                error("Failed to finalize downloaded APK")
            }
            onProgress(downloaded, downloaded, 100)
            finalFile
        }.onFailure { err ->
            if (err is CancellationException) throw err
        }
    }

    fun launchApkInstaller(context: Context, apkFile: File): Result<String> = runCatching {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O && !context.packageManager.canRequestPackageInstalls()) {
            val settingsIntent = Intent(
                Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES,
                Uri.parse("package:${context.packageName}")
            ).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            context.startActivity(settingsIntent)
            return@runCatching "Allow 'Install unknown apps' for PyPulse Analytics AI, then tap Install again."
        }
        val uri = FileProvider.getUriForFile(context, "${context.packageName}.fileprovider", apkFile)
        val installIntent = Intent(Intent.ACTION_VIEW).apply {
            setDataAndType(uri, "application/vnd.android.package-archive")
            addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION or Intent.FLAG_ACTIVITY_NEW_TASK)
        }
        context.startActivity(installIntent)
        "Opened Android installer for ${apkFile.name}."
    }

    private fun openRedirected(urlStr: String, acceptGitHub: Boolean = false): HttpURLConnection {
        var current = urlStr
        repeat(8) {
            val conn = (URL(current).openConnection() as HttpURLConnection).apply {
                instanceFollowRedirects = false
                connectTimeout = 15_000
                readTimeout = 30_000
                setRequestProperty("User-Agent", "PyPulseAnalyticsAI-Android")
                if (acceptGitHub) {
                    setRequestProperty("Accept", "application/vnd.github+json")
                }
            }
            val code = conn.responseCode
            if (code in 300..399) {
                val loc = conn.getHeaderField("Location") ?: error("Redirect missing Location header")
                conn.disconnect()
                current = URL(URL(current), loc).toString()
            } else {
                return conn
            }
        }
        error("Too many redirects")
    }
}
