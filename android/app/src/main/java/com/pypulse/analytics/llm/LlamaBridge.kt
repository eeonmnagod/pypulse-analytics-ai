package com.pypulse.analytics.llm

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.flow
import kotlinx.coroutines.flow.flowOn
import kotlinx.coroutines.withContext

object LlamaBridge {
    private var initialized = false

    init {
        System.loadLibrary("llama_jni")
    }

    external fun nativeInit(nativeLibDir: String)
    external fun nativeLoadModel(modelPath: String, nCtx: Int, temp: Float): Int
    external fun nativeProcessSystemPrompt(systemPrompt: String): Int
    external fun nativeProcessUserPrompt(userPrompt: String, nPredict: Int): Int
    external fun nativeGenerateNextToken(): String?
    external fun nativeCancelGeneration()
    external fun nativeUnload()
    external fun nativeSystemInfo(): String

    @Synchronized
    fun ensureInitialized(nativeLibDir: String) {
        if (!initialized) {
            nativeInit(nativeLibDir)
            initialized = true
        }
    }

    suspend fun loadModel(nativeLibDir: String, modelPath: String, nCtx: Int = 4096, temp: Float = 0.2f): Result<Unit> =
        withContext(Dispatchers.IO) {
            runCatching {
                ensureInitialized(nativeLibDir)
                val rc = nativeLoadModel(modelPath, nCtx, temp)
                if (rc != 0) {
                    error("Failed to load GGUF model (code $rc). Device RAM may be insufficient for this quantization.")
                }
            }
        }

    suspend fun unloadModel() = withContext(Dispatchers.IO) {
        nativeUnload()
    }

    fun cancelGeneration() {
        nativeCancelGeneration()
    }

    fun streamCompletion(
        systemPrompt: String,
        userPrompt: String,
        maxTokens: Int = 1024
    ): Flow<String> = flow {
        val sysRc = nativeProcessSystemPrompt(systemPrompt)
        if (sysRc != 0) error("Failed processing system prompt (code $sysRc)")

        val usrRc = nativeProcessUserPrompt(userPrompt, maxTokens)
        if (usrRc != 0) error("Failed processing user prompt (code $usrRc)")

        while (true) {
            val tok = nativeGenerateNextToken() ?: break
            if (tok.isNotEmpty()) {
                emit(tok)
            }
        }
    }.flowOn(Dispatchers.IO)
}
