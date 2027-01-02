package com.pypulse.analytics.ota

import android.content.Context
import android.util.Base64
import com.chaquo.python.Python
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import org.json.JSONObject
import java.io.File
import java.io.FileOutputStream
import java.net.HttpURLConnection
import java.net.URL
import java.security.MessageDigest
import java.util.zip.ZipInputStream

const val DEFAULT_HOTPATCH_MANIFEST_URL =
    "https://raw.githubusercontent.com/eeonmnagod/pypulse-analytics-ai/releases/ota/hotpatch.json"
const val DEFAULT_HOTPATCH_API_FALLBACK_URL =
    "https://api.github.com/repos/eeonmnagod/pypulse-analytics-ai/contents/ota/hotpatch.json?ref=releases"

data class HotPatchState(
    val status: String = "idle", // idle, checking, up_to_date, downloading, ready_to_reload, applied, rolled_back, error
    val appliedPatchVersion: Int = 0,
    val stagedPatchVersion: Int = 0,
    val reloadRequired: Boolean = false,
    val message: String? = null,
    val error: String? = null
)

object HotPatchManager {
    private const val PREFS = "pypulse_hotpatch"

    private fun rootDir(context: Context) = File(context.filesDir, "hotpatch").apply { mkdirs() }
    private fun activeDir(context: Context) = File(rootDir(context), "active")
    private fun prevDir(context: Context) = File(rootDir(context), "prev")
    private fun stagingDir(context: Context) = File(rootDir(context), "staging")

    fun getAppliedPatchVersion(context: Context): Int =
        context.getSharedPreferences(PREFS, Context.MODE_PRIVATE).getInt("appliedPatchVersion", 0)

    fun installActivePatchOnSysPath(context: Context) {
        val active = activeDir(context)
        if (!active.isDirectory || getAppliedPatchVersion(context) <= 0) return
        val py = Python.getInstance()
        val verifyJson = runCatching {
            py.getModule("analytics_runner").callAttr("verify_hotpatch_dir", active.absolutePath).toString()
        }.getOrNull()
        val ok = verifyJson != null && runCatching { JSONObject(verifyJson).optBoolean("ok", false) }.getOrDefault(false)
        if (!ok) {
            rollback(context)
            return
        }
        val sysPath = py.getModule("sys").get("path")
        val pathStr = active.absolutePath
        if (sysPath != null) {
            sysPath.callAttr("insert", 0, pathStr)
            runCatching {
                val importlib = py.getModule("importlib")
                for (modName in listOf("utility_analytics", "analytics_runner")) {
                    if (File(active, "$modName.py").isFile) {
                        importlib.callAttr("reload", py.getModule(modName))
                    }
                }
            }
        }
    }

    suspend fun checkAndStage(context: Context, currentVersionCode: Int): HotPatchState = withContext(Dispatchers.IO) {
        val prefs = context.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
        val applied = prefs.getInt("appliedPatchVersion", 0)
        runCatching {
            val busted = "$DEFAULT_HOTPATCH_MANIFEST_URL?t=${System.currentTimeMillis()}"
            val rawJson = runCatching {
                val c = openRedirected(busted)
                if (c.responseCode !in 200..299) error("HTTP ${c.responseCode}")
                c.inputStream.bufferedReader().readText()
            }.getOrElse {
                val api = openRedirected(DEFAULT_HOTPATCH_API_FALLBACK_URL, acceptGitHub = true)
                if (api.responseCode !in 200..299) error("Hot-patch API HTTP ${api.responseCode}")
                val obj = JSONObject(api.inputStream.bufferedReader().readText())
                val b64 = obj.getString("content").replace("\n", "")
                String(Base64.decode(b64, Base64.DEFAULT), Charsets.UTF_8)
            }
            val manifest = JSONObject(rawJson)
            val patchVersion = manifest.getInt("patchVersion")
            val minBinCode = manifest.optInt("minBinaryVersionCode", 0)
            if (minBinCode > currentVersionCode || patchVersion <= applied) {
                return@runCatching HotPatchState(
                    status = "up_to_date",
                    appliedPatchVersion = applied,
                    message = "Python helpers are up to date."
                )
            }
            val asset = manifest.getJSONObject("platforms").getJSONObject("android")
            val url = asset.getString("url")
            val expectedSha = asset.optString("sha256", "").trim()

            val zipFile = File(rootDir(context), "hotpatch-android.zip.part")
            val conn = openRedirected(url)
            if (conn.responseCode !in 200..299) error("Hot-patch download HTTP ${conn.responseCode}")
            val digest = MessageDigest.getInstance("SHA-256")
            conn.inputStream.use { input ->
                FileOutputStream(zipFile).use { output ->
                    val buf = ByteArray(16 * 1024)
                    while (true) {
                        val n = input.read(buf)
                        if (n == -1) break
                        output.write(buf, 0, n)
                        digest.update(buf, 0, n)
                    }
                }
            }
            val actualSha = digest.digest().joinToString("") { "%02x".format(it) }
            if (expectedSha.isNotBlank() && !actualSha.equals(expectedSha, ignoreCase = true)) {
                zipFile.delete()
                error("Hot-patch SHA-256 mismatch")
            }

            val stage = stagingDir(context)
            if (stage.exists()) stage.deleteRecursively()
            stage.mkdirs()
            unzipSafe(zipFile, stage)
            zipFile.delete()

            val py = Python.getInstance()
            val verifyRaw = py.getModule("analytics_runner")
                .callAttr("verify_hotpatch_dir", stage.absolutePath).toString()
            val verifyObj = JSONObject(verifyRaw)
            if (!verifyObj.optBoolean("ok", false)) {
                stage.deleteRecursively()
                error("Python verification failed: ${verifyObj.optString("error")}")
            }

            prefs.edit().putInt("stagedPatchVersion", patchVersion).apply()
            HotPatchState(
                status = "ready_to_reload",
                appliedPatchVersion = applied,
                stagedPatchVersion = patchVersion,
                reloadRequired = true,
                message = "Hot-patch #$patchVersion verified — tap Reload to apply."
            )
        }.getOrElse { err ->
            HotPatchState(
                status = "error",
                appliedPatchVersion = applied,
                error = err.message ?: "Hot-patch check failed"
            )
        }
    }

    suspend fun applyStaged(context: Context): HotPatchState = withContext(Dispatchers.IO) {
        val prefs = context.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
        val stage = stagingDir(context)
        val stagedVer = prefs.getInt("stagedPatchVersion", 0)
        if (!stage.isDirectory || stagedVer <= 0) {
            return@withContext HotPatchState(status = "error", error = "No staged hot-patch available.")
        }
        val active = activeDir(context)
        val prev = prevDir(context)
        if (prev.exists()) prev.deleteRecursively()
        if (active.exists()) active.renameTo(prev)
        if (!stage.renameTo(active)) {
            if (prev.exists()) prev.renameTo(active)
            return@withContext HotPatchState(status = "error", error = "Failed promoting hot-patch.")
        }
        prefs.edit()
            .putInt("appliedPatchVersion", stagedVer)
            .putInt("stagedPatchVersion", 0)
            .apply()
        val appliedRes = runCatching { installActivePatchOnSysPath(context) }
        if (appliedRes.isFailure) {
            return@withContext rollback(context)
        }
        HotPatchState(
            status = "applied",
            appliedPatchVersion = stagedVer,
            reloadRequired = false,
            message = "Applied hot-patch #$stagedVer."
        )
    }

    fun rollback(context: Context): HotPatchState {
        val active = activeDir(context)
        val prev = prevDir(context)
        if (active.exists()) active.deleteRecursively()
        if (prev.exists()) prev.renameTo(active)
        context.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
            .edit()
            .putInt("appliedPatchVersion", 0)
            .putInt("stagedPatchVersion", 0)
            .apply()
        return HotPatchState(
            status = "rolled_back",
            appliedPatchVersion = 0,
            reloadRequired = false,
            message = "Rolled back to bundled baseline Python helpers."
        )
    }

    private fun unzipSafe(zipFile: File, destDir: File) {
        val destCanonical = destDir.canonicalPath + File.separator
        ZipInputStream(zipFile.inputStream()).use { zis ->
            while (true) {
                val entry = zis.nextEntry ?: break
                if (entry.isDirectory) continue
                val outFile = File(destDir, entry.name)
                if (!outFile.canonicalPath.startsWith(destCanonical)) {
                    error("Unsafe zip path: ${entry.name}")
                }
                outFile.parentFile?.mkdirs()
                FileOutputStream(outFile).use { fos -> zis.copyTo(fos) }
            }
        }
    }

    private fun openRedirected(urlStr: String, acceptGitHub: Boolean = false): HttpURLConnection {
        var current = urlStr
        repeat(8) {
            val conn = (URL(current).openConnection() as HttpURLConnection).apply {
                instanceFollowRedirects = false
                connectTimeout = 15_000
                readTimeout = 30_000
                setRequestProperty("User-Agent", "PyPulseAnalyticsAI-Android")
                if (acceptGitHub) setRequestProperty("Accept", "application/vnd.github+json")
            }
            val code = conn.responseCode
            if (code in 300..399) {
                val loc = conn.getHeaderField("Location") ?: error("Redirect missing Location")
                conn.disconnect()
                current = URL(URL(current), loc).toString()
            } else {
                return conn
            }
        }
        error("Too many redirects")
    }
}
