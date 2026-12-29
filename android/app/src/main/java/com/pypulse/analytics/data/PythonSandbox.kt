package com.pypulse.analytics.data

import com.chaquo.python.Python
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import org.json.JSONObject
import java.io.File
import java.util.UUID

data class PythonExecutionResult(
    val exitCode: Int,
    val stdout: String,
    val stderr: String,
    val chartPaths: List<String>,
    val durationMs: Long
)

class PythonSandbox(private val datasetManager: DatasetManager) {
    suspend fun execute(code: String): PythonExecutionResult = withContext(Dispatchers.IO) {
        val runDir = File(datasetManager.outputsDir, "run_${UUID.randomUUID().toString().take(8)}")
        runDir.mkdirs()

        val py = Python.getInstance()
        val module = py.getModule("analytics_runner")
        val raw = module.callAttr(
            "run_analytics_code",
            code,
            datasetManager.workspaceDir.absolutePath,
            runDir.absolutePath
        ).toString()

        val obj = JSONObject(raw)
        val chartsArr = obj.optJSONArray("charts")
        val charts = buildList {
            if (chartsArr != null) {
                for (i in 0 until chartsArr.length()) {
                    add(chartsArr.getString(i))
                }
            }
        }
        PythonExecutionResult(
            exitCode = obj.optInt("exitCode", 1),
            stdout = obj.optString("stdout", ""),
            stderr = obj.optString("stderr", ""),
            chartPaths = charts,
            durationMs = obj.optLong("durationMs", 0L)
        )
    }
}
