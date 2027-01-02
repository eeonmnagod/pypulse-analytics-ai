package com.pypulse.analytics.llm

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.flow
import kotlinx.coroutines.flow.flowOn
import org.json.JSONArray
import org.json.JSONObject
import java.io.BufferedReader
import java.io.InputStreamReader
import java.net.HttpURLConnection
import java.net.URL

data class MobileModelSpec(
    val id: String,
    val name: String,
    val fileName: String,
    val sizeLabel: String,
    val minRamLabel: String,
    val downloadUrl: String,
    val description: String,
    val recommended: Boolean = false,
    val supportsThinking: Boolean = false,
    val paramSizeB: Double = 0.0
)

object ModelCatalog {
    val models = listOf(
        MobileModelSpec(
            id = "qwen2.5-coder-0.5b",
            name = "Qwen2.5-Coder 0.5B Instruct (Q4_K_M)",
            fileName = "qwen2.5-coder-0.5b-instruct-q4_k_m.gguf",
            sizeLabel = "~398 MB",
            minRamLabel = "4 GB+ Phone RAM",
            downloadUrl = "https://huggingface.co/Qwen/Qwen2.5-Coder-0.5B-Instruct-GGUF/resolve/main/qwen2.5-coder-0.5b-instruct-q4_k_m.gguf",
            description = "Fastest offline model; works across almost all modern Android phones.",
            recommended = true,
            paramSizeB = 0.5
        ),
        MobileModelSpec(
            id = "qwen2.5-coder-1.5b",
            name = "Qwen2.5-Coder 1.5B Instruct (Q4_K_M)",
            fileName = "qwen2.5-coder-1.5b-instruct-q4_k_m.gguf",
            sizeLabel = "~986 MB",
            minRamLabel = "6 GB+ Phone RAM",
            downloadUrl = "https://huggingface.co/Qwen/Qwen2.5-Coder-1.5B-Instruct-GGUF/resolve/main/qwen2.5-coder-1.5b-instruct-q4_k_m.gguf",
            description = "Significantly better pandas, numpy, and matplotlib coding accuracy.",
            paramSizeB = 1.5
        ),
        MobileModelSpec(
            id = "gemma-3-1b-it",
            name = "Gemma 3 1B IT (Q4_K_M)",
            fileName = "google_gemma-3-1b-it-Q4_K_M.gguf",
            sizeLabel = "~806 MB",
            minRamLabel = "6 GB+ Phone RAM",
            downloadUrl = "https://huggingface.co/bartowski/google_gemma-3-1b-it-GGUF/resolve/main/google_gemma-3-1b-it-Q4_K_M.gguf",
            description = "Compact Google open-weights model for fast summaries & utility report Q&A.",
            paramSizeB = 1.0
        ),
        MobileModelSpec(
            id = "qwen3-1.7b",
            name = "Qwen3 1.7B (Q4_K_M — Auto Fast Mode)",
            fileName = "Qwen3-1.7B-Q4_K_M.gguf",
            sizeLabel = "~1.11 GB",
            minRamLabel = "6-8 GB Phone RAM",
            downloadUrl = "https://huggingface.co/Qwen/Qwen3-1.7B-GGUF/resolve/main/Qwen3-1.7B-Q4_K_M.gguf",
            description = "Next-gen compact Qwen3; auto-runs in Fast (/no_think) mode on Android.",
            supportsThinking = true,
            paramSizeB = 1.7
        ),
        MobileModelSpec(
            id = "qwen2.5-coder-3b",
            name = "Qwen2.5-Coder 3B Instruct (Q4_K_M)",
            fileName = "qwen2.5-coder-3b-instruct-q4_k_m.gguf",
            sizeLabel = "~1.93 GB",
            minRamLabel = "8 GB+ Phone RAM",
            downloadUrl = "https://huggingface.co/Qwen/Qwen2.5-Coder-3B-Instruct-GGUF/resolve/main/qwen2.5-coder-3b-instruct-q4_k_m.gguf",
            description = "High accuracy on multi-step analytics & regressions for flagship devices.",
            paramSizeB = 3.0
        ),
        MobileModelSpec(
            id = "phi-4-mini",
            name = "Phi-4-mini Instruct (Q4_K_M)",
            fileName = "microsoft_Phi-4-mini-instruct-Q4_K_M.gguf",
            sizeLabel = "~2.49 GB",
            minRamLabel = "8-12 GB Flagship RAM",
            downloadUrl = "https://huggingface.co/bartowski/microsoft_Phi-4-mini-instruct-GGUF/resolve/main/microsoft_Phi-4-mini-instruct-Q4_K_M.gguf",
            description = "Compact Microsoft reasoning & math model strong on tabular/engineering formulas.",
            paramSizeB = 3.8
        )
    )
}

object LanEndpointClient {
    fun streamChat(
        baseUrl: String,
        modelName: String,
        systemPrompt: String,
        userPrompt: String
    ): Flow<String> = flow {
        val cleanBase = baseUrl.trimEnd('/')
        val fullUrl = if (cleanBase.endsWith("/chat/completions")) cleanBase else "$cleanBase/v1/chat/completions"

        val messages = JSONArray().apply {
            put(JSONObject().put("role", "system").put("content", systemPrompt))
            put(JSONObject().put("role", "user").put("content", userPrompt))
        }
        val body = JSONObject().apply {
            if (modelName.isNotBlank()) put("model", modelName)
            put("messages", messages)
            put("stream", true)
            put("temperature", 0.2)
            put("max_tokens", 1200)
        }

        val conn = (URL(fullUrl).openConnection() as HttpURLConnection).apply {
            requestMethod = "POST"
            connectTimeout = 10_000
            readTimeout = 120_000
            doOutput = true
            setRequestProperty("Content-Type", "application/json")
        }

        conn.outputStream.use { it.write(body.toString().toByteArray(Charsets.UTF_8)) }

        val code = conn.responseCode
        if (code !in 200..299) {
            val err = conn.errorStream?.bufferedReader()?.readText() ?: "HTTP $code"
            error("LAN endpoint error ($code): $err")
        }

        BufferedReader(InputStreamReader(conn.inputStream)).use { reader ->
            while (true) {
                val line = reader.readLine() ?: break
                val trimmed = line.trim()
                if (!trimmed.startsWith("data:")) continue
                val data = trimmed.removePrefix("data:").trim()
                if (data == "[DONE]") break
                runCatching {
                    val obj = JSONObject(data)
                    val choices = obj.optJSONArray("choices")
                    if (choices != null && choices.length() > 0) {
                        val delta = choices.getJSONObject(0).optJSONObject("delta")
                        val token = delta?.optString("content", "") ?: ""
                        if (token.isNotEmpty()) emit(token)
                    }
                }
            }
        }
    }.flowOn(Dispatchers.IO)
}
