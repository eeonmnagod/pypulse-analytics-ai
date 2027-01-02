package com.pypulse.analytics.data

import android.content.Context
import android.content.Intent
import android.net.Uri
import android.util.Base64
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import org.json.JSONArray
import org.json.JSONObject
import java.io.BufferedReader
import java.io.File
import java.io.FileOutputStream
import java.io.InputStreamReader
import java.net.HttpURLConnection
import java.net.InetAddress
import java.net.ServerSocket
import java.net.URL
import java.net.URLDecoder
import java.net.URLEncoder
import java.security.MessageDigest
import java.security.SecureRandom

const val DEFAULT_DRIVE_FOLDER_ID = "1Z4ANKI3rslUDfPkbTlgHnLAnjVl8rqoj"

data class FeederEntry(
    val feederCode: String,
    val feederName: String,
    val msn: String,
    val substationName: String,
    val mf: Double,
    val voltageLevel: String
)

data class DriveUiState(
    val clientId: String = "",
    val hasClientSecret: Boolean = false,
    val folderId: String = DEFAULT_DRIVE_FOLDER_ID,
    val signedIn: Boolean = false,
    val email: String = "",
    val authPending: Boolean = false,
    val masterSourceFile: String = "",
    val masterTotalFeeders: Int = 0,
    val masterOffice: String = "",
    val masterDownloadedAt: String = "",
    val statusMessage: String? = null,
    val error: String? = null,
    val busy: Boolean = false,
    val searchMatches: List<FeederEntry> = emptyList()
)

class GoogleDriveClient(private val context: Context, private val datasetManager: DatasetManager) {
    private val prefs = context.getSharedPreferences("pypulse_drive", Context.MODE_PRIVATE)
    private val cacheDir = File(context.filesDir, "drive_cache").apply { mkdirs() }
    private val filesCacheDir = File(cacheDir, "files").apply { mkdirs() }
    val masterIndexFile = File(cacheDir, "feeder_master_index.json")

    fun loadState(): DriveUiState {
        val accessTok = prefs.getString("accessToken", "") ?: ""
        val refreshTok = prefs.getString("refreshToken", "") ?: ""
        return DriveUiState(
            clientId = prefs.getString("clientId", "") ?: "",
            hasClientSecret = !(prefs.getString("clientSecret", "").isNullOrBlank()),
            folderId = prefs.getString("folderId", DEFAULT_DRIVE_FOLDER_ID)?.ifBlank { DEFAULT_DRIVE_FOLDER_ID } ?: DEFAULT_DRIVE_FOLDER_ID,
            signedIn = accessTok.isNotBlank() || refreshTok.isNotBlank(),
            email = prefs.getString("email", "") ?: "",
            masterSourceFile = prefs.getString("masterSourceFile", "") ?: "",
            masterTotalFeeders = prefs.getInt("masterTotalFeeders", 0),
            masterOffice = prefs.getString("masterOffice", "") ?: "",
            masterDownloadedAt = prefs.getString("masterDownloadedAt", "") ?: ""
        )
    }

    fun saveConfig(clientId: String, clientSecret: String, keepSecret: Boolean, folderIdInput: String) {
        val cleanFolder = extractFolderId(folderIdInput)
        val ed = prefs.edit()
            .putString("clientId", clientId.trim())
            .putString("folderId", cleanFolder)
        if (!keepSecret || clientSecret.isNotBlank()) {
            ed.putString("clientSecret", clientSecret.trim())
        }
        ed.apply()
    }

    suspend fun startOAuthSignIn(): Result<String> = withContext(Dispatchers.IO) {
        runCatching {
            val clientId = prefs.getString("clientId", "")?.trim() ?: ""
            val clientSecret = prefs.getString("clientSecret", "")?.trim() ?: ""
            if (clientId.isBlank()) error("Enter your Google Cloud Desktop OAuth Client ID and tap Save Config first.")

            val rng = SecureRandom()
            val verifierBytes = ByteArray(32).also { rng.nextBytes(it) }
            val verifier = Base64.encodeToString(verifierBytes, Base64.URL_SAFE or Base64.NO_WRAP or Base64.NO_PADDING)
            val challenge = Base64.encodeToString(
                MessageDigest.getInstance("SHA-256").digest(verifier.toByteArray(Charsets.US_ASCII)),
                Base64.URL_SAFE or Base64.NO_WRAP or Base64.NO_PADDING
            )
            val stateBytes = ByteArray(16).also { rng.nextBytes(it) }
            val oauthState = Base64.encodeToString(stateBytes, Base64.URL_SAFE or Base64.NO_WRAP or Base64.NO_PADDING)

            val server = ServerSocket(0, 1, InetAddress.getByName("127.0.0.1"))
            server.soTimeout = 180_000
            val port = server.localPort
            val redirectUri = "http://127.0.0.1:$port/oauth/callback"

            val authUrl = "https://accounts.google.com/o/oauth2/v2/auth?" + listOf(
                "client_id=${enc(clientId)}",
                "redirect_uri=${enc(redirectUri)}",
                "response_type=code",
                "scope=${enc("https://www.googleapis.com/auth/drive.readonly")}",
                "access_type=offline",
                "prompt=consent",
                "state=${enc(oauthState)}",
                "code_challenge=${enc(challenge)}",
                "code_challenge_method=S256"
            ).joinToString("&")

            withContext(Dispatchers.Main) {
                val intent = Intent(Intent.ACTION_VIEW, Uri.parse(authUrl)).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                context.startActivity(intent)
            }

            server.use { srv ->
                val socket = srv.accept()
                socket.use { s ->
                    val reader = BufferedReader(InputStreamReader(s.getInputStream()))
                    val reqLine = reader.readLine() ?: error("Empty OAuth callback")
                    val path = reqLine.split(" ").getOrNull(1) ?: ""
                    val query = path.substringAfter("?", "")
                    val params = query.split("&").mapNotNull { kv ->
                        val idx = kv.indexOf('=')
                        if (idx <= 0) null
                        else URLDecoder.decode(kv.substring(0, idx), "UTF-8") to URLDecoder.decode(kv.substring(idx + 1), "UTF-8")
                    }.toMap()

                    val replyHtml = if (params["state"] != oauthState || params["error"] != null || params["code"].isNullOrBlank()) {
                        "<html><body style='font-family:sans-serif;padding:24px;'><h2>Sign-in cancelled</h2><p>Return to PyPulse Analytics AI.</p></body></html>"
                    } else {
                        "<html><body style='font-family:sans-serif;padding:24px;'><h2>Connected to Google Drive!</h2><p>You may return to PyPulse Analytics AI.</p></body></html>"
                    }
                    val respBytes = replyHtml.toByteArray(Charsets.UTF_8)
                    val out = s.getOutputStream()
                    out.write("HTTP/1.1 200 OK\r\nContent-Type: text/html; charset=utf-8\r\nContent-Length: ${respBytes.size}\r\nConnection: close\r\n\r\n".toByteArray())
                    out.write(respBytes)
                    out.flush()

                    if (params["state"] != oauthState) error("OAuth state mismatch")
                    params["error"]?.let { error("Google sign-in denied: $it") }
                    val code = params["code"] ?: error("Missing OAuth code")

                    val tokObj = exchangeToken(
                        mapOf(
                            "client_id" to clientId,
                            "code" to code,
                            "code_verifier" to verifier,
                            "grant_type" to "authorization_code",
                            "redirect_uri" to redirectUri
                        ).let { m -> if (clientSecret.isNotBlank()) m + ("client_secret" to clientSecret) else m }
                    )
                    val access = tokObj.getString("access_token")
                    val refresh = tokObj.optString("refresh_token", "")
                    val expiresIn = tokObj.optLong("expires_in", 3600L)
                    val email = fetchUserEmail(access)
                    prefs.edit()
                        .putString("accessToken", access)
                        .putString("refreshToken", refresh.ifBlank { prefs.getString("refreshToken", "") ?: "" })
                        .putLong("expiresAt", System.currentTimeMillis() / 1000L + expiresIn)
                        .putString("email", email)
                        .apply()
                    email.ifBlank { "Google account" }
                }
            }
        }
    }

    fun signOut() {
        prefs.edit()
            .remove("accessToken")
            .remove("refreshToken")
            .remove("expiresAt")
            .remove("email")
            .apply()
    }

    private suspend fun ensureToken(): String = withContext(Dispatchers.IO) {
        val access = prefs.getString("accessToken", "") ?: ""
        val refresh = prefs.getString("refreshToken", "") ?: ""
        val expiresAt = prefs.getLong("expiresAt", 0L)
        if (access.isNotBlank() && System.currentTimeMillis() / 1000L + 60 < expiresAt) return@withContext access
        if (refresh.isBlank()) error("Not signed in to Google Drive.")
        val clientId = prefs.getString("clientId", "")?.trim() ?: ""
        val clientSecret = prefs.getString("clientSecret", "")?.trim() ?: ""
        val fields = mutableMapOf(
            "client_id" to clientId,
            "refresh_token" to refresh,
            "grant_type" to "refresh_token"
        )
        if (clientSecret.isNotBlank()) fields["client_secret"] = clientSecret
        val tokObj = exchangeToken(fields)
        val newAccess = tokObj.getString("access_token")
        val expiresIn = tokObj.optLong("expires_in", 3600L)
        prefs.edit()
            .putString("accessToken", newAccess)
            .putLong("expiresAt", System.currentTimeMillis() / 1000L + expiresIn)
            .apply()
        newAccess
    }

    suspend fun syncFeederMaster(): Result<DriveUiState> = withContext(Dispatchers.IO) {
        runCatching {
            val token = ensureToken()
            val folderId = prefs.getString("folderId", DEFAULT_DRIVE_FOLDER_ID)?.ifBlank { DEFAULT_DRIVE_FOLDER_ID } ?: DEFAULT_DRIVE_FOLDER_ID
            val q = "'${escQ(folderId)}' in parents and trashed = false and mimeType = 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet' and name contains 'Feeder Master'"
            val files = searchFiles(token, q, "modifiedTime desc", 10)
            if (files.isEmpty()) error("No 'Feeder Master*.xlsx' file found in folder.")
            val f = files.first()
            val safeName = f.second.replace(Regex("[^A-Za-z0-9._-]"), "_")
            val localFile = File(cacheDir, safeName)
            downloadFile(token, f.first, localFile)
            localFile.copyTo(File(datasetManager.workspaceDir, safeName), overwrite = true)

            val resJson = JSONObject(datasetManager.parseFeederMaster(localFile.absolutePath, masterIndexFile.absolutePath))
            if (!resJson.optBoolean("ok", false)) error(resJson.optString("error", "Failed parsing Feeder Master"))
            prefs.edit()
                .putString("masterSourceFile", resJson.optString("sourceFile"))
                .putString("masterLocalPath", localFile.absolutePath)
                .putInt("masterTotalFeeders", resJson.optInt("totalFeeders"))
                .putString("masterOffice", resJson.optString("officeName"))
                .putString("masterDownloadedAt", resJson.optString("reportDownloadDateTime"))
                .apply()
            loadState().copy(statusMessage = "Indexed ${resJson.optInt("totalFeeders")} feeders from ${resJson.optString("sourceFile")}.")
        }
    }

    fun searchMaster(query: String): List<FeederEntry> {
        if (!masterIndexFile.exists()) return emptyList()
        val qLow = query.trim().lowercase()
        return runCatching {
            val arr = JSONObject(masterIndexFile.readText()).optJSONArray("feeders") ?: JSONArray()
            val out = mutableListOf<FeederEntry>()
            for (i in 0 until arr.length()) {
                val o = arr.getJSONObject(i)
                val fc = o.optString("feederCode")
                val msn = o.optString("msn")
                val fn = o.optString("feederName")
                val ss = o.optString("substationName")
                if (qLow.isEmpty() || fc.lowercase().contains(qLow) || msn.lowercase().contains(qLow) || fn.lowercase().contains(qLow) || ss.lowercase().contains(qLow)) {
                    out.add(FeederEntry(fc, fn, msn, ss, o.optDouble("mf", 1.0), o.optString("voltageLevel")))
                    if (out.size >= 20) break
                }
            }
            out
        }.getOrDefault(emptyList())
    }

    suspend fun fetchAndRunReport(
        query: String,
        dateFrom: String,
        dateTo: String,
        touSlotsJson: String,
        usePrimary: Boolean,
        includeSecondary: Boolean
    ): Result<JSONObject> = withContext(Dispatchers.IO) {
        runCatching {
            val qTrim = query.trim()
            if (qTrim.isEmpty()) error("Enter an MSN or Feeder Code.")
            val token = ensureToken()
            val folderId = prefs.getString("folderId", DEFAULT_DRIVE_FOLDER_ID)?.ifBlank { DEFAULT_DRIVE_FOLDER_ID } ?: DEFAULT_DRIVE_FOLDER_ID
            val masterPath = prefs.getString("masterLocalPath", "") ?: ""

            var targetMsn = ""
            var targetFeederCode = ""
            if (masterIndexFile.exists()) {
                val arr = JSONObject(masterIndexFile.readText()).optJSONArray("feeders") ?: JSONArray()
                for (i in 0 until arr.length()) {
                    val o = arr.getJSONObject(i)
                    if (o.optString("feederCode").equals(qTrim, true) || o.optString("msn").equals(qTrim, true)) {
                        targetMsn = o.optString("msn").uppercase()
                        targetFeederCode = o.optString("feederCode")
                        break
                    }
                }
            }
            if (targetMsn.isBlank()) targetMsn = qTrim.uppercase()

            val dq = "'${escQ(folderId)}' in parents and trashed = false and mimeType = 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet' and fullText contains '${escQ(targetMsn)}'"
            val allHits = searchFiles(token, dq, "modifiedTime desc", 30)
            val preferred = allHits.filter {
                val nl = it.second.lowercase()
                nl.contains("lscount") || nl.contains("load") || nl.contains("ip ls")
            }.ifEmpty {
                allHits.filter { !it.second.lowercase().contains("feeder master") }
            }.take(12)

            if (preferred.isEmpty()) error("No load-survey .xlsx files found in Drive containing $targetMsn.")

            val localPaths = mutableListOf<String>()
            for ((fid, fname) in preferred) {
                val safe = fname.replace(Regex("[^A-Za-z0-9._-]"), "_")
                val cached = File(filesCacheDir, "${fid}_$safe")
                if (!cached.exists()) downloadFile(token, fid, cached)
                localPaths.add(cached.absolutePath)
                cached.copyTo(File(datasetManager.workspaceDir, safe), overwrite = true)
            }

            val rawReport = datasetManager.runTouReport(
                filePaths = localPaths,
                masterPath = if (masterPath.isNotBlank() && File(masterPath).exists()) masterPath else "",
                msn = targetMsn,
                feederCode = targetFeederCode,
                dateFrom = dateFrom.trim(),
                dateTo = dateTo.trim(),
                touSlotsJson = touSlotsJson,
                usePrimary = usePrimary,
                includeSecondary = includeSecondary
            )
            val obj = JSONObject(rawReport)
            if (!obj.optBoolean("ok", false)) error(obj.optString("error", "Report generation failed"))
            obj
        }
    }

    private fun exchangeToken(fields: Map<String, String>): JSONObject {
        val body = fields.entries.joinToString("&") { "${enc(it.key)}=${enc(it.value)}" }
        val conn = (URL("https://oauth2.googleapis.com/token").openConnection() as HttpURLConnection).apply {
            requestMethod = "POST"
            doOutput = true
            connectTimeout = 15_000
            readTimeout = 20_000
            setRequestProperty("Content-Type", "application/x-www-form-urlencoded")
        }
        conn.outputStream.use { it.write(body.toByteArray(Charsets.UTF_8)) }
        val code = conn.responseCode
        val text = (if (code in 200..299) conn.inputStream else conn.errorStream).bufferedReader().readText()
        if (code !in 200..299) error("OAuth token error (HTTP $code): $text")
        return JSONObject(text)
    }

    private fun fetchUserEmail(token: String): String = runCatching {
        val conn = (URL("https://www.googleapis.com/drive/v3/about?fields=user(emailAddress)").openConnection() as HttpURLConnection).apply {
            connectTimeout = 10_000
            readTimeout = 10_000
            setRequestProperty("Authorization", "Bearer $token")
        }
        if (conn.responseCode in 200..299) {
            JSONObject(conn.inputStream.bufferedReader().readText()).getJSONObject("user").optString("emailAddress", "")
        } else ""
    }.getOrDefault("")

    private fun searchFiles(token: String, query: String, orderBy: String, maxResults: Int): List<Pair<String, String>> {
        val url = "https://www.googleapis.com/drive/v3/files?q=${enc(query)}&pageSize=$maxResults&fields=${enc("files(id,name)")}&supportsAllDrives=true&includeItemsFromAllDrives=true&orderBy=${enc(orderBy)}"
        val conn = (URL(url).openConnection() as HttpURLConnection).apply {
            connectTimeout = 15_000
            readTimeout = 25_000
            setRequestProperty("Authorization", "Bearer $token")
        }
        val code = conn.responseCode
        val text = (if (code in 200..299) conn.inputStream else conn.errorStream).bufferedReader().readText()
        if (code !in 200..299) error("Drive search HTTP $code: $text")
        val arr = JSONObject(text).optJSONArray("files") ?: return emptyList()
        return (0 until arr.length()).map {
            val o = arr.getJSONObject(it)
            o.getString("id") to o.getString("name")
        }
    }

    private fun downloadFile(token: String, fileId: String, dest: File) {
        val url = "https://www.googleapis.com/drive/v3/files/${enc(fileId)}?alt=media&supportsAllDrives=true"
        val conn = (URL(url).openConnection() as HttpURLConnection).apply {
            connectTimeout = 15_000
            readTimeout = 90_000
            setRequestProperty("Authorization", "Bearer $token")
        }
        if (conn.responseCode !in 200..299) {
            val err = conn.errorStream?.bufferedReader()?.readText() ?: "HTTP ${conn.responseCode}"
            error("Drive download failed: $err")
        }
        val tmp = File(dest.parentFile, "${dest.name}.part")
        conn.inputStream.use { input -> FileOutputStream(tmp).use { output -> input.copyTo(output) } }
        if (dest.exists()) dest.delete()
        if (!tmp.renameTo(dest)) error("Failed finalizing downloaded file")
    }

    private fun extractFolderId(input: String): String {
        val s = input.trim()
        if (s.isBlank()) return DEFAULT_DRIVE_FOLDER_ID
        val idx = s.indexOf("/folders/")
        if (idx >= 0) {
            val rest = s.substring(idx + "/folders/".length)
            return rest.takeWhile { it != '?' && it != '/' && it != '#' && it != '&' }.ifBlank { DEFAULT_DRIVE_FOLDER_ID }
        }
        return s
    }

    private fun enc(s: String): String = URLEncoder.encode(s, "UTF-8")
    private fun escQ(s: String): String = s.replace("\\", "\\\\").replace("'", "\\'")
}
