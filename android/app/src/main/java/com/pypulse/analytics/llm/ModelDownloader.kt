package com.pypulse.analytics.llm

import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.withContext
import java.io.File
import java.io.FileOutputStream
import java.net.HttpURLConnection
import java.net.URL

data class DownloadProgress(
    val modelId: String = "",
    val active: Boolean = false,
    val downloadedBytes: Long = 0L,
    val totalBytes: Long = 0L,
    val percent: Int = 0,
    val error: String? = null
)

object ModelDownloader {
    suspend fun downloadModel(
        spec: MobileModelSpec,
        modelsDir: File,
        onProgress: (DownloadProgress) -> Unit
    ): Result<File> = withContext(Dispatchers.IO) {
        runCatching {
            if (!modelsDir.exists()) modelsDir.mkdirs()
            val finalFile = File(modelsDir, spec.fileName)
            val partFile = File(modelsDir, "${spec.fileName}.part")

            var existingBytes = if (partFile.exists()) partFile.length() else 0L
            val conn = openRedirectedConnection(spec.downloadUrl, existingBytes)

            val status = conn.responseCode
            val append = status == HttpURLConnection.HTTP_PARTIAL
            if (!append) {
                existingBytes = 0L
            }
            if (status !in 200..299) {
                error("Download failed with HTTP $status")
            }

            val contentLen = conn.contentLengthLong
            val totalBytes = if (contentLen > 0) contentLen + existingBytes else 0L

            onProgress(
                DownloadProgress(
                    modelId = spec.id,
                    active = true,
                    downloadedBytes = existingBytes,
                    totalBytes = totalBytes,
                    percent = if (totalBytes > 0) ((existingBytes * 100) / totalBytes).toInt() else 0
                )
            )

            val buffer = ByteArray(64 * 1024)
            var downloaded = existingBytes
            var lastEmit = 0L

            conn.inputStream.use { input ->
                FileOutputStream(partFile, append).use { output ->
                    while (true) {
                        currentCoroutineContext().ensureActive()
                        val read = input.read(buffer)
                        if (read == -1) break
                        output.write(buffer, 0, read)
                        downloaded += read
                        val now = System.currentTimeMillis()
                        if (now - lastEmit > 200L) {
                            lastEmit = now
                            val pct = if (totalBytes > 0) ((downloaded * 100) / totalBytes).toInt() else 0
                            onProgress(
                                DownloadProgress(
                                    modelId = spec.id,
                                    active = true,
                                    downloadedBytes = downloaded,
                                    totalBytes = totalBytes,
                                    percent = pct
                                )
                            )
                        }
                    }
                }
            }

            if (finalFile.exists()) finalFile.delete()
            if (!partFile.renameTo(finalFile)) {
                error("Failed to finalize downloaded GGUF file")
            }

            onProgress(
                DownloadProgress(
                    modelId = spec.id,
                    active = false,
                    downloadedBytes = downloaded,
                    totalBytes = downloaded,
                    percent = 100
                )
            )
            finalFile
        }.onFailure { err ->
            if (err is CancellationException) throw err
            onProgress(DownloadProgress(modelId = spec.id, active = false, error = err.message))
        }
    }

    private fun openRedirectedConnection(urlStr: String, rangeStart: Long): HttpURLConnection {
        var current = urlStr
        repeat(8) {
            val conn = (URL(current).openConnection() as HttpURLConnection).apply {
                instanceFollowRedirects = false
                connectTimeout = 15_000
                readTimeout = 30_000
                if (rangeStart > 0) {
                    setRequestProperty("Range", "bytes=$rangeStart-")
                }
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
        error("Too many redirects downloading model")
    }
}
