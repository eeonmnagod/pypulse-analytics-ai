package com.pypulse.analytics.data

import android.content.Context
import android.net.Uri
import android.provider.OpenableColumns
import com.chaquo.python.Python
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import org.json.JSONObject
import java.io.File

data class DatasetFile(
    val name: String,
    val sizeBytes: Long,
    val path: String
)

data class ColumnSchema(
    val name: String,
    val dtype: String,
    val nulls: Int,
    val unique: Int,
    val samples: List<String>,
    val min: Double? = null,
    val max: Double? = null,
    val mean: Double? = null
)

data class DatasetSchema(
    val ok: Boolean,
    val fileName: String = "",
    val rows: Int = 0,
    val cols: Int = 0,
    val columns: List<ColumnSchema> = emptyList(),
    val previewHeaders: List<String> = emptyList(),
    val previewRows: List<List<String>> = emptyList(),
    val error: String? = null
)

class DatasetManager(private val context: Context) {
    val workspaceDir: File = File(context.filesDir, "workspace").apply { mkdirs() }
    val outputsDir: File = File(context.filesDir, "outputs").apply { mkdirs() }
    val modelsDir: File = File(context.filesDir, "models").apply { mkdirs() }

    suspend fun seedSamplesIfNeeded() = withContext(Dispatchers.IO) {
        val assetFiles = context.assets.list("sample_data") ?: return@withContext
        for (name in assetFiles) {
            val dest = File(workspaceDir, name)
            if (!dest.exists()) {
                context.assets.open("sample_data/$name").use { input ->
                    dest.outputStream().use { output -> input.copyTo(output) }
                }
            }
        }
    }

    suspend fun listDatasets(): List<DatasetFile> = withContext(Dispatchers.IO) {
        workspaceDir.listFiles()
            ?.filter { it.isFile && it.extension.lowercase() in setOf("csv", "tsv", "json", "xlsx") }
            ?.sortedBy { it.name }
            ?.map { DatasetFile(it.name, it.length(), it.absolutePath) }
            ?: emptyList()
    }

    suspend fun deleteDataset(fileName: String): Boolean = withContext(Dispatchers.IO) {
        val target = File(workspaceDir, fileName)
        target.exists() && target.delete()
    }

    suspend fun parseFeederMaster(inputPath: String, outputJsonPath: String): String = withContext(Dispatchers.IO) {
        Python.getInstance().getModule("analytics_runner")
            .callAttr("parse_feeder_master_json", inputPath, outputJsonPath)
            .toString()
    }

    suspend fun runTouReport(
        filePaths: List<String>,
        masterPath: String,
        msn: String,
        feederCode: String,
        dateFrom: String,
        dateTo: String,
        touSlotsJson: String,
        usePrimary: Boolean,
        includeSecondary: Boolean
    ): String = withContext(Dispatchers.IO) {
        val runDir = File(outputsDir, "tou_${System.currentTimeMillis()}").apply { mkdirs() }
        val filesJson = org.json.JSONArray(filePaths).toString()
        Python.getInstance().getModule("analytics_runner").callAttr(
            "run_tou_report_json",
            filesJson,
            masterPath,
            msn,
            feederCode,
            dateFrom,
            dateTo,
            touSlotsJson,
            usePrimary,
            includeSecondary,
            runDir.absolutePath
        ).toString()
    }

    suspend fun importFromUri(uri: Uri): Result<DatasetFile> = withContext(Dispatchers.IO) {
        runCatching {
            val displayName = resolveDisplayName(uri)
            val safeName = displayName.replace(Regex("[^A-Za-z0-9._-]"), "_")
            val dest = File(workspaceDir, safeName)
            context.contentResolver.openInputStream(uri)?.use { input ->
                dest.outputStream().use { output -> input.copyTo(output) }
            } ?: error("Cannot open selected dataset URI")
            DatasetFile(dest.name, dest.length(), dest.absolutePath)
        }
    }

    suspend fun inspectSchema(fileName: String): DatasetSchema = withContext(Dispatchers.IO) {
        val target = File(workspaceDir, fileName)
        if (!target.exists()) {
            return@withContext DatasetSchema(ok = false, error = "Dataset not found: $fileName")
        }
        val py = Python.getInstance()
        val module = py.getModule("analytics_runner")
        val rawJson = module.callAttr("inspect_dataset", target.absolutePath).toString()
        parseSchemaJson(rawJson)
    }

    suspend fun inspectSchemaSummaryJson(fileName: String): String = withContext(Dispatchers.IO) {
        val target = File(workspaceDir, fileName)
        if (!target.exists()) return@withContext "{}"
        val py = Python.getInstance()
        val module = py.getModule("analytics_runner")
        module.callAttr("inspect_dataset", target.absolutePath).toString()
    }

    private fun resolveDisplayName(uri: Uri): String {
        context.contentResolver.query(uri, null, null, null, null)?.use { cursor ->
            val idx = cursor.getColumnIndex(OpenableColumns.DISPLAY_NAME)
            if (idx >= 0 && cursor.moveToFirst()) {
                return cursor.getString(idx)
            }
        }
        return uri.lastPathSegment?.substringAfterLast('/') ?: "dataset.csv"
    }

    companion object {
        fun parseSchemaJson(raw: String): DatasetSchema {
            val obj = JSONObject(raw)
            if (!obj.optBoolean("ok", false)) {
                return DatasetSchema(ok = false, error = obj.optString("error", "Inspect failed"))
            }
            val colsArr = obj.optJSONArray("columns")
            val cols = buildList {
                if (colsArr != null) {
                    for (i in 0 until colsArr.length()) {
                        val c = colsArr.getJSONObject(i)
                        val sampArr = c.optJSONArray("samples")
                        val samples = buildList {
                            if (sampArr != null) {
                                for (j in 0 until sampArr.length()) add(sampArr.getString(j))
                            }
                        }
                        add(
                            ColumnSchema(
                                name = c.getString("name"),
                                dtype = c.getString("dtype"),
                                nulls = c.optInt("nulls", 0),
                                unique = c.optInt("unique", 0),
                                samples = samples,
                                min = if (c.has("min")) c.getDouble("min") else null,
                                max = if (c.has("max")) c.getDouble("max") else null,
                                mean = if (c.has("mean")) c.getDouble("mean") else null
                            )
                        )
                    }
                }
            }
            val hdrArr = obj.optJSONArray("previewHeaders")
            val headers = buildList {
                if (hdrArr != null) {
                    for (i in 0 until hdrArr.length()) add(hdrArr.getString(i))
                }
            }
            val rowsArr = obj.optJSONArray("previewRows")
            val rows = buildList {
                if (rowsArr != null) {
                    for (i in 0 until rowsArr.length()) {
                        val r = rowsArr.getJSONArray(i)
                        add(buildList {
                            for (j in 0 until r.length()) add(r.getString(j))
                        })
                    }
                }
            }
            return DatasetSchema(
                ok = true,
                fileName = obj.optString("fileName"),
                rows = obj.optInt("rows"),
                cols = obj.optInt("cols"),
                columns = cols,
                previewHeaders = headers,
                previewRows = rows
            )
        }
    }
}
