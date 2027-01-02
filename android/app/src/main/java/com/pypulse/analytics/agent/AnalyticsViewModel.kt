package com.pypulse.analytics.agent

import android.app.Application
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.provider.OpenableColumns
import androidx.core.content.FileProvider
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import com.pypulse.analytics.data.DatasetFile
import com.pypulse.analytics.data.DatasetManager
import com.pypulse.analytics.data.DatasetSchema
import com.pypulse.analytics.data.DriveUiState
import com.pypulse.analytics.data.GoogleDriveClient
import com.pypulse.analytics.data.PythonExecutionResult
import com.pypulse.analytics.data.PythonSandbox
import com.pypulse.analytics.llm.DownloadProgress
import com.pypulse.analytics.llm.LanEndpointClient
import com.pypulse.analytics.llm.LlamaBridge
import com.pypulse.analytics.llm.MobileModelSpec
import com.pypulse.analytics.llm.ModelDownloader
import com.pypulse.analytics.ota.DEFAULT_OTA_MANIFEST_URL
import com.pypulse.analytics.ota.HotPatchManager
import com.pypulse.analytics.ota.HotPatchState
import com.pypulse.analytics.ota.OtaState
import com.pypulse.analytics.ota.OtaUpdater
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import org.json.JSONArray
import org.json.JSONObject
import java.io.File
import java.util.UUID

enum class InferenceBackend {
    ON_DEVICE_GGUF,
    LAN_ENDPOINT
}

data class ChatMessage(
    val id: String = UUID.randomUUID().toString(),
    val role: String, // "user", "assistant", "execution", "system"
    val content: String,
    val codeBlocks: List<String> = emptyList(),
    val executionResult: PythonExecutionResult? = null
)

data class LocalModelFile(
    val name: String,
    val path: String,
    val sizeBytes: Long
)

data class TouSlot(
    val name: String,
    val start: String,
    val end: String
)

data class UtilityReportUi(
    val title: String,
    val subtitle: String,
    val kpis: List<Pair<String, String>>,
    val touRows: List<String>,
    val alerts: List<String>,
    val xlsxPath: String,
    val jsonPath: String,
    val chartPaths: List<String>,
    val sandboxCode: String
)

data class AppUiState(
    val backend: InferenceBackend = InferenceBackend.ON_DEVICE_GGUF,
    val activeModelName: String? = null,
    val thinkingMode: String = "standard",
    val modelLoading: Boolean = false,
    val modelError: String? = null,
    val lanUrl: String = "http://192.168.1.100:11434",
    val lanModelName: String = "qwen2.5-coder:7b",
    val localModels: List<LocalModelFile> = emptyList(),
    val downloadProgress: DownloadProgress = DownloadProgress(),
    val otaState: OtaState = OtaState(),
    val hotPatchState: HotPatchState = HotPatchState(),
    val driveState: DriveUiState = DriveUiState(),
    val touSlots: List<TouSlot> = defaultIndianTouSlots(),
    val utilityBusy: Boolean = false,
    val utilityError: String? = null,
    val utilityReport: UtilityReportUi? = null,
    val datasets: List<DatasetFile> = emptyList(),
    val selectedDatasets: Set<String> = emptySet(),
    val inspectedSchema: DatasetSchema? = null,
    val messages: List<ChatMessage> = listOf(
        ChatMessage(
            role = "system",
            content = "PyPulse Analytics AI v1.2.0 ready. Load an open-weights GGUF model in Models, import CSV/JSON/XLSX or connect Google Drive in Utility, and run analytics or Indian TOD/TOU reports offline."
        )
    ),
    val isGenerating: Boolean = false,
    val autoRun: Boolean = true,
    val autoFix: Boolean = true,
    val editorCode: String = """import matplotlib.pyplot as plt

df = load_dataset("retail_sales.csv")
print(df.groupby("region")[["units_sold", "revenue", "profit"]].sum())

ax = df.groupby("month")["revenue"].sum().plot(kind="bar", title="Monthly Revenue")
ax.set_ylabel("Revenue ($)")
plt.tight_layout()
plt.show()
""",
    val lastExecution: PythonExecutionResult? = null,
    val isExecutingPython: Boolean = false
)

fun defaultIndianTouSlots(): List<TouSlot> = listOf(
    TouSlot("Peak", "06:00", "10:00"),
    TouSlot("Normal", "10:00", "18:00"),
    TouSlot("Peak", "18:00", "22:00"),
    TouSlot("Off-Peak", "22:00", "06:00")
)

class AnalyticsViewModel(application: Application) : AndroidViewModel(application) {
    private val datasetManager = DatasetManager(application)
    private val driveClient = GoogleDriveClient(application, datasetManager)
    private val pythonSandbox = PythonSandbox(datasetManager)
    private val nativeLibDir: String = application.applicationInfo.nativeLibraryDir
    private val otaPrefs = application.getSharedPreferences("pypulse_ota", Context.MODE_PRIVATE)
    private val touPrefs = application.getSharedPreferences("pypulse_tou", Context.MODE_PRIVATE)

    private val _uiState = MutableStateFlow(AppUiState())
    val uiState: StateFlow<AppUiState> = _uiState.asStateFlow()

    private var downloadJob: Job? = null
    private var otaDownloadJob: Job? = null
    private var generationJob: Job? = null

    init {
        val (curVer, curCode) = OtaUpdater.getInstalledVersion(application)
        val autoCheck = otaPrefs.getBoolean("autoCheck", true)
        val autoDownload = otaPrefs.getBoolean("autoDownload", false)
        val manifestUrl = otaPrefs.getString("manifestUrl", DEFAULT_OTA_MANIFEST_URL) ?: DEFAULT_OTA_MANIFEST_URL
        val savedSlots = loadSavedTouSlots()
        _uiState.update {
            it.copy(
                otaState = OtaState(
                    currentVersion = curVer,
                    currentVersionCode = curCode,
                    autoCheck = autoCheck,
                    autoDownload = autoDownload,
                    manifestUrl = manifestUrl
                ),
                hotPatchState = HotPatchState(
                    appliedPatchVersion = HotPatchManager.getAppliedPatchVersion(application)
                ),
                driveState = driveClient.loadState(),
                touSlots = savedSlots
            )
        }
        viewModelScope.launch {
            datasetManager.seedSamplesIfNeeded()
            refreshDatasets()
            refreshLocalModels()
            _uiState.value.datasets.firstOrNull()?.let { first ->
                _uiState.update { it.copy(selectedDatasets = setOf(first.name)) }
                inspectDataset(first.name)
            }
            if (autoCheck) {
                checkForUpdates()
                delay(2000L)
                checkHotPatch(curCode)
            }
        }
    }

    private fun loadSavedTouSlots(): List<TouSlot> {
        val raw = touPrefs.getString("slotsJson", null) ?: return defaultIndianTouSlots()
        return runCatching {
            val arr = JSONArray(raw)
            val list = (0 until arr.length()).map {
                val o = arr.getJSONObject(it)
                TouSlot(o.getString("name"), o.getString("start"), o.getString("end"))
            }
            list.ifEmpty { defaultIndianTouSlots() }
        }.getOrDefault(defaultIndianTouSlots())
    }

    private fun touSlotsToJson(slots: List<TouSlot>): String {
        return JSONArray().apply {
            slots.forEach { s ->
                put(JSONObject().put("name", s.name).put("start", s.start).put("end", s.end))
            }
        }.toString()
    }

    fun saveTouSlots(slots: List<TouSlot>) {
        val clean = slots.ifEmpty { defaultIndianTouSlots() }
        touPrefs.edit().putString("slotsJson", touSlotsToJson(clean)).apply()
        _uiState.update { it.copy(touSlots = clean) }
    }

    fun resetTouSlots() = saveTouSlots(defaultIndianTouSlots())

    fun newChat() {
        stopGeneration()
        _uiState.update {
            it.copy(
                messages = listOf(
                    ChatMessage(
                        role = "system",
                        content = "New chat started. Select dataset(s) and enter a prompt."
                    )
                )
            )
        }
    }

    fun refreshDatasets() {
        viewModelScope.launch {
            val list = datasetManager.listDatasets()
            _uiState.update { st ->
                val valid = list.map { it.name }.toSet()
                st.copy(datasets = list, selectedDatasets = st.selectedDatasets.intersect(valid))
            }
        }
    }

    fun deleteDataset(name: String) {
        viewModelScope.launch {
            if (datasetManager.deleteDataset(name)) {
                _uiState.update {
                    it.copy(
                        selectedDatasets = it.selectedDatasets - name,
                        inspectedSchema = if (it.inspectedSchema?.fileName == name) null else it.inspectedSchema
                    )
                }
                refreshDatasets()
            }
        }
    }

    fun toggleDatasetSelection(name: String) {
        _uiState.update { st ->
            val next = if (name in st.selectedDatasets) st.selectedDatasets - name else st.selectedDatasets + name
            st.copy(selectedDatasets = next)
        }
    }

    fun inspectDataset(name: String) {
        viewModelScope.launch {
            val schema = datasetManager.inspectSchema(name)
            _uiState.update { it.copy(inspectedSchema = schema) }
        }
    }

    fun importDatasetUri(uri: Uri) {
        viewModelScope.launch {
            datasetManager.importFromUri(uri).onSuccess { ds ->
                refreshDatasets()
                _uiState.update { it.copy(selectedDatasets = it.selectedDatasets + ds.name) }
                inspectDataset(ds.name)
            }
        }
    }

    fun refreshLocalModels() {
        viewModelScope.launch(Dispatchers.IO) {
            val files = datasetManager.modelsDir.listFiles()
                ?.filter { it.isFile && it.extension.equals("gguf", ignoreCase = true) }
                ?.sortedBy { it.name }
                ?.map { LocalModelFile(it.name, it.absolutePath, it.length()) }
                ?: emptyList()
            _uiState.update { it.copy(localModels = files) }
        }
    }

    fun downloadCatalogModel(spec: MobileModelSpec) {
        if (downloadJob?.isActive == true) return
        downloadJob = viewModelScope.launch {
            ModelDownloader.downloadModel(spec, datasetManager.modelsDir) { prog ->
                _uiState.update { it.copy(downloadProgress = prog) }
            }.onSuccess { file ->
                refreshLocalModels()
                loadLocalModel(file.absolutePath, file.name)
            }
        }
    }

    fun cancelDownload() {
        downloadJob?.cancel()
        _uiState.update { it.copy(downloadProgress = DownloadProgress()) }
    }

    fun importGgufUri(uri: Uri) {
        viewModelScope.launch {
            _uiState.update { it.copy(modelLoading = true, modelError = null) }
            withContext(Dispatchers.IO) {
                runCatching {
                    val resolver = getApplication<Application>().contentResolver
                    val name = resolver.query(uri, null, null, null, null)?.use { c ->
                        val idx = c.getColumnIndex(OpenableColumns.DISPLAY_NAME)
                        if (idx >= 0 && c.moveToFirst()) c.getString(idx) else null
                    } ?: "custom_model.gguf"
                    val safe = name.replace(Regex("[^A-Za-z0-9._-]"), "_")
                    val dest = File(datasetManager.modelsDir, safe)
                    resolver.openInputStream(uri)?.use { input ->
                        dest.outputStream().use { output -> input.copyTo(output) }
                    } ?: error("Cannot read selected GGUF file")
                    dest
                }
            }.onSuccess { file ->
                refreshLocalModels()
                loadLocalModel(file.absolutePath, file.name)
            }.onFailure { err ->
                _uiState.update { it.copy(modelLoading = false, modelError = err.message) }
            }
        }
    }

    fun loadLocalModel(path: String, displayName: String) {
        viewModelScope.launch {
            _uiState.update { it.copy(modelLoading = true, modelError = null) }
            LlamaBridge.loadModel(nativeLibDir, path)
                .onSuccess {
                    val mode = PromptEngine.resolveThinkingMode(displayName, isMobile = true)
                    _uiState.update {
                        it.copy(
                            backend = InferenceBackend.ON_DEVICE_GGUF,
                            activeModelName = displayName,
                            thinkingMode = mode,
                            modelLoading = false,
                            modelError = null
                        )
                    }
                }
                .onFailure { err ->
                    _uiState.update {
                        it.copy(
                            modelLoading = false,
                            modelError = err.message ?: "Failed to load model"
                        )
                    }
                }
        }
    }

    fun unloadModel() {
        viewModelScope.launch {
            LlamaBridge.unloadModel()
            _uiState.update { it.copy(activeModelName = null, thinkingMode = "standard") }
        }
    }

    fun setBackend(backend: InferenceBackend) {
        _uiState.update { it.copy(backend = backend, modelError = null) }
    }

    fun setLanConfig(url: String, model: String) {
        _uiState.update { it.copy(lanUrl = url, lanModelName = model) }
    }

    fun updateEditorCode(code: String) {
        _uiState.update { it.copy(editorCode = code) }
    }

    fun setAutoRun(enabled: Boolean) {
        _uiState.update { it.copy(autoRun = enabled) }
    }

    fun setAutoFix(enabled: Boolean) {
        _uiState.update { it.copy(autoFix = enabled) }
    }

    fun runPython(code: String) {
        viewModelScope.launch {
            _uiState.update { it.copy(editorCode = code, isExecutingPython = true) }
            val result = pythonSandbox.execute(code)
            _uiState.update { it.copy(isExecutingPython = false, lastExecution = result) }
        }
    }

    fun stopGeneration() {
        LlamaBridge.cancelGeneration()
        generationJob?.cancel()
        _uiState.update { it.copy(isGenerating = false) }
    }

    fun sendPrompt(promptText: String) {
        val trimmed = promptText.trim()
        if (trimmed.isEmpty() || _uiState.value.isGenerating) return

        val state = _uiState.value
        if (state.backend == InferenceBackend.ON_DEVICE_GGUF && state.activeModelName == null) {
            _uiState.update {
                it.copy(
                    messages = it.messages + ChatMessage(
                        role = "system",
                        content = "No local GGUF model is loaded yet. Open the Models tab to download a model or pick a local .gguf file."
                    )
                )
            }
            return
        }

        val activeModel = if (state.backend == InferenceBackend.ON_DEVICE_GGUF) state.activeModelName else state.lanModelName
        val thinkingMode = PromptEngine.resolveThinkingMode(activeModel, isMobile = true)

        generationJob = viewModelScope.launch {
            val userMsg = ChatMessage(role = "user", content = trimmed)
            val assistantId = UUID.randomUUID().toString()
            _uiState.update {
                it.copy(
                    isGenerating = true,
                    thinkingMode = thinkingMode,
                    messages = it.messages + userMsg + ChatMessage(id = assistantId, role = "assistant", content = "")
                )
            }

            val summaries = state.selectedDatasets.map { name ->
                name to datasetManager.inspectSchemaSummaryJson(name)
            }
            val systemPrompt = PromptEngine.buildSystemPrompt(summaries, thinkingMode)

            val replyBuffer = StringBuilder()
            val runResult = runCatching {
                streamFromActiveBackend(systemPrompt, trimmed).collect { tok ->
                    replyBuffer.append(tok)
                    val cur = PromptEngine.stripThinkingTags(replyBuffer.toString())
                    updateAssistantMessage(assistantId, cur, PromptEngine.extractPythonBlocks(replyBuffer.toString()))
                }
            }

            if (runResult.isFailure) {
                val err = runResult.exceptionOrNull()?.message ?: "Generation failed"
                updateAssistantMessage(assistantId, "Error: $err", emptyList())
                _uiState.update { it.copy(isGenerating = false) }
                return@launch
            }

            var finalReply = PromptEngine.stripThinkingTags(replyBuffer.toString())
            var blocks = PromptEngine.extractPythonBlocks(replyBuffer.toString())
            updateAssistantMessage(assistantId, finalReply, blocks)

            if (_uiState.value.autoRun && blocks.isNotEmpty()) {
                var code = blocks.last()
                _uiState.update { it.copy(editorCode = code, isExecutingPython = true) }
                var execRes = pythonSandbox.execute(code)
                _uiState.update {
                    it.copy(
                        isExecutingPython = false,
                        lastExecution = execRes,
                        messages = it.messages + ChatMessage(
                            role = "execution",
                            content = "Sandbox Run #1 (exit ${execRes.exitCode}, ${execRes.durationMs}ms)",
                            executionResult = execRes
                        )
                    )
                }

                if (_uiState.value.autoFix && execRes.exitCode != 0) {
                    for (attempt in 2..3) {
                        if (execRes.exitCode == 0) break
                        val fixPrompt = buildString {
                            appendLine("Previous code:")
                            appendLine("```python")
                            appendLine(code)
                            appendLine("```")
                            appendLine("Failed with traceback:")
                            appendLine(execRes.stderr)
                            appendLine("Fix the code using load_dataset() and exact column names, and respond with a single corrected ```python ... ``` block.")
                        }
                        val fixMsgId = UUID.randomUUID().toString()
                        _uiState.update {
                            it.copy(
                                messages = it.messages + ChatMessage(
                                    id = fixMsgId,
                                    role = "assistant",
                                    content = "Auto-fixing error (attempt $attempt)..."
                                )
                            )
                        }
                        val fixBuf = StringBuilder()
                        val fixRun = runCatching {
                            streamFromActiveBackend(systemPrompt, fixPrompt).collect { tok ->
                                fixBuf.append(tok)
                                val cur = PromptEngine.stripThinkingTags(fixBuf.toString())
                                updateAssistantMessage(fixMsgId, cur, PromptEngine.extractPythonBlocks(fixBuf.toString()))
                            }
                        }
                        if (fixRun.isFailure) break
                        finalReply = PromptEngine.stripThinkingTags(fixBuf.toString())
                        blocks = PromptEngine.extractPythonBlocks(fixBuf.toString())
                        updateAssistantMessage(fixMsgId, finalReply, blocks)
                        if (blocks.isEmpty()) break

                        code = blocks.last()
                        _uiState.update { it.copy(editorCode = code, isExecutingPython = true) }
                        execRes = pythonSandbox.execute(code)
                        _uiState.update {
                            it.copy(
                                isExecutingPython = false,
                                lastExecution = execRes,
                                messages = it.messages + ChatMessage(
                                    role = "execution",
                                    content = "Sandbox Run #$attempt (exit ${execRes.exitCode}, ${execRes.durationMs}ms)",
                                    executionResult = execRes
                                )
                            )
                        }
                    }
                }
            }

            _uiState.update { it.copy(isGenerating = false) }
        }
    }

    // --- Utility / TOU & Google Drive Actions ---
    fun runLocalTouReport(
        datasetName: String,
        masterName: String,
        msn: String,
        feederCode: String,
        dateFrom: String,
        dateTo: String,
        usePrimary: Boolean,
        includeSecondary: Boolean
    ) {
        viewModelScope.launch {
            _uiState.update { it.copy(utilityBusy = true, utilityError = null) }
            runCatching {
                val targetFile = File(datasetManager.workspaceDir, datasetName)
                if (!targetFile.exists()) error("Select a dataset in Workspace first.")
                val masterPath = if (masterName.isNotBlank()) File(datasetManager.workspaceDir, masterName).absolutePath else ""
                val raw = datasetManager.runTouReport(
                    filePaths = listOf(targetFile.absolutePath),
                    masterPath = masterPath,
                    msn = msn,
                    feederCode = feederCode,
                    dateFrom = dateFrom,
                    dateTo = dateTo,
                    touSlotsJson = touSlotsToJson(_uiState.value.touSlots),
                    usePrimary = usePrimary,
                    includeSecondary = includeSecondary
                )
                val obj = JSONObject(raw)
                if (!obj.optBoolean("ok", false)) error(obj.optString("error", "TOU report failed"))
                parseReportUi(obj)
            }.onSuccess { ui ->
                _uiState.update {
                    it.copy(
                        utilityBusy = false,
                        utilityReport = ui,
                        utilityError = null,
                        editorCode = ui.sandboxCode.ifBlank { it.editorCode }
                    )
                }
            }.onFailure { err ->
                _uiState.update { it.copy(utilityBusy = false, utilityError = err.message) }
            }
        }
    }

    fun saveDriveConfig(clientId: String, clientSecret: String, keepSecret: Boolean, folderId: String) {
        driveClient.saveConfig(clientId, clientSecret, keepSecret, folderId)
        _uiState.update { it.copy(driveState = driveClient.loadState().copy(statusMessage = "OAuth config saved.")) }
    }

    fun driveSignIn() {
        viewModelScope.launch {
            _uiState.update { it.copy(driveState = it.driveState.copy(authPending = true, error = null, statusMessage = "Opening Google sign-in...")) }
            driveClient.startOAuthSignIn()
                .onSuccess { email ->
                    _uiState.update {
                        it.copy(driveState = driveClient.loadState().copy(authPending = false, statusMessage = "Signed in as $email"))
                    }
                }
                .onFailure { err ->
                    _uiState.update {
                        it.copy(driveState = driveClient.loadState().copy(authPending = false, error = err.message))
                    }
                }
        }
    }

    fun driveSignOut() {
        driveClient.signOut()
        _uiState.update { it.copy(driveState = driveClient.loadState().copy(statusMessage = "Signed out.")) }
    }

    fun driveSyncMaster() {
        viewModelScope.launch {
            _uiState.update { it.copy(driveState = it.driveState.copy(busy = true, error = null, statusMessage = "Syncing Feeder Master...")) }
            driveClient.syncFeederMaster()
                .onSuccess { next ->
                    _uiState.update { it.copy(driveState = next) }
                    refreshDatasets()
                }
                .onFailure { err ->
                    _uiState.update { it.copy(driveState = it.driveState.copy(busy = false, error = err.message)) }
                }
        }
    }

    fun driveSearchMaster(query: String) {
        val matches = driveClient.searchMaster(query)
        _uiState.update { it.copy(driveState = it.driveState.copy(searchMatches = matches)) }
    }

    fun driveRunReport(query: String, dateFrom: String, dateTo: String, usePrimary: Boolean, includeSecondary: Boolean) {
        viewModelScope.launch {
            _uiState.update {
                it.copy(
                    utilityBusy = true,
                    utilityError = null,
                    driveState = it.driveState.copy(busy = true, error = null, statusMessage = "Searching Drive for $query...")
                )
            }
            driveClient.fetchAndRunReport(
                query = query,
                dateFrom = dateFrom,
                dateTo = dateTo,
                touSlotsJson = touSlotsToJson(_uiState.value.touSlots),
                usePrimary = usePrimary,
                includeSecondary = includeSecondary
            ).onSuccess { obj ->
                val ui = parseReportUi(obj)
                _uiState.update {
                    it.copy(
                        utilityBusy = false,
                        utilityReport = ui,
                        editorCode = ui.sandboxCode.ifBlank { it.editorCode },
                        driveState = it.driveState.copy(busy = false, statusMessage = "Generated report for ${ui.title}.")
                    )
                }
                refreshDatasets()
            }.onFailure { err ->
                _uiState.update {
                    it.copy(
                        utilityBusy = false,
                        utilityError = err.message,
                        driveState = it.driveState.copy(busy = false, error = err.message)
                    )
                }
            }
        }
    }

    fun shareOutputFile(path: String, mimeType: String) {
        val file = File(path)
        if (!file.exists()) return
        val ctx = getApplication<Application>()
        runCatching {
            val uri = FileProvider.getUriForFile(ctx, "${ctx.packageName}.fileprovider", file)
            val intent = Intent(Intent.ACTION_SEND).apply {
                type = mimeType
                putExtra(Intent.EXTRA_STREAM, uri)
                addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION or Intent.FLAG_ACTIVITY_NEW_TASK)
            }
            ctx.startActivity(Intent.createChooser(intent, "Share Report").addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
        }
    }

    private fun parseReportUi(obj: JSONObject): UtilityReportUi {
        val fm = obj.optJSONObject("feederMaster")
        val kpis = obj.optJSONObject("kpis") ?: JSONObject()
        val fc = obj.optString("feederCode").ifBlank { "-" }
        val fn = fm?.optString("feederName").orEmpty()
        val msn = obj.optString("msn").ifBlank { "-" }
        val ss = fm?.optString("substationName").orEmpty()
        val mode = if (obj.optBoolean("usePrimary", true)) "Primary (× Mf)" else "Secondary Raw"
        val mf = obj.optJSONObject("scaling")?.optDouble("mf", 1.0) ?: 1.0
        val kpiList = listOf(
            "Total kWh" to kpis.optString("totalKwh", "-"),
            "Avg kW" to kpis.optString("avgKw", "-"),
            "Peak MD (kW)" to kpis.optString("peakKw", "-"),
            "Load Factor" to "${kpis.optString("loadFactorPercent", "-")}%",
            "Avg PF" to kpis.optString("avgPowerFactor", "-"),
            "Coverage" to "${kpis.optString("coveragePercent", "-")}%"
        )
        val touArr = obj.optJSONArray("touSummary") ?: JSONArray()
        val touRows = (0 until touArr.length()).map {
            val t = touArr.getJSONObject(it)
            "${t.optString("slot")}: ${t.optDouble("kwh")} kWh (${t.optDouble("kwhSharePercent")}%) | Avg ${t.optString("avgKw")} kW | Max ${t.optString("maxKw")} kW"
        }
        val alArr = obj.optJSONArray("alerts") ?: JSONArray()
        val alerts = (0 until alArr.length()).map {
            val a = alArr.getJSONObject(it)
            "[${a.optString("severity").uppercase()}] ${a.optString("message")}"
        }
        val chArr = obj.optJSONArray("charts") ?: JSONArray()
        val charts = (0 until chArr.length()).map { chArr.getString(it) }
        return UtilityReportUi(
            title = "Feeder $fc${if (fn.isNotBlank()) " — $fn" else ""}",
            subtitle = "MSN: $msn • SS: ${ss.ifBlank { "-" }} • $mode • MF=$mf",
            kpis = kpiList,
            touRows = touRows,
            alerts = alerts,
            xlsxPath = obj.optString("xlsxPath"),
            jsonPath = obj.optString("jsonPath"),
            chartPaths = charts,
            sandboxCode = obj.optString("sandboxCode")
        )
    }

    // --- Hot-Patch OTA ---
    private fun checkHotPatch(currentVersionCode: Int) {
        viewModelScope.launch {
            val st = HotPatchManager.checkAndStage(getApplication(), currentVersionCode)
            _uiState.update { it.copy(hotPatchState = st) }
        }
    }

    fun applyHotPatch() {
        viewModelScope.launch {
            val st = HotPatchManager.applyStaged(getApplication())
            _uiState.update { it.copy(hotPatchState = st) }
        }
    }

    fun dismissHotPatchToast() {
        _uiState.update { it.copy(hotPatchState = it.hotPatchState.copy(reloadRequired = false)) }
    }

    fun rollbackHotPatch() {
        val st = HotPatchManager.rollback(getApplication())
        _uiState.update { it.copy(hotPatchState = st) }
    }

    private fun streamFromActiveBackend(systemPrompt: String, userPrompt: String) =
        if (_uiState.value.backend == InferenceBackend.ON_DEVICE_GGUF) {
            LlamaBridge.streamCompletion(systemPrompt, userPrompt)
        } else {
            LanEndpointClient.streamChat(
                baseUrl = _uiState.value.lanUrl,
                modelName = _uiState.value.lanModelName,
                systemPrompt = systemPrompt,
                userPrompt = userPrompt
            )
        }

    fun checkForUpdates() {
        val current = _uiState.value.otaState
        if (current.status == "checking" || current.status == "downloading") return
        viewModelScope.launch {
            _uiState.update { it.copy(otaState = it.otaState.copy(status = "checking", error = null, message = null)) }
            OtaUpdater.fetchLatestAsset(current.manifestUrl)
                .onSuccess { asset ->
                    if (asset.versionCode > current.currentVersionCode) {
                        _uiState.update {
                            it.copy(
                                otaState = it.otaState.copy(
                                    status = "available",
                                    latest = asset,
                                    error = null,
                                    message = "Update v${asset.version} is available (current: v${current.currentVersion})."
                                )
                            )
                        }
                        if (current.autoDownload) {
                            downloadUpdate()
                        }
                    } else {
                        _uiState.update {
                            it.copy(
                                otaState = it.otaState.copy(
                                    status = "up_to_date",
                                    latest = asset,
                                    error = null,
                                    message = "You are on the latest version (v${current.currentVersion})."
                                )
                            )
                        }
                    }
                }
                .onFailure { err ->
                    _uiState.update {
                        it.copy(
                            otaState = it.otaState.copy(
                                status = "error",
                                error = err.message ?: "Update check failed"
                            )
                        )
                    }
                }
        }
    }

    fun downloadUpdate() {
        val asset = _uiState.value.otaState.latest ?: return
        if (otaDownloadJob?.isActive == true) return
        otaDownloadJob = viewModelScope.launch {
            _uiState.update {
                it.copy(
                    otaState = it.otaState.copy(
                        status = "downloading",
                        downloadedBytes = 0L,
                        totalBytes = asset.sizeBytes,
                        percent = 0,
                        error = null,
                        message = "Downloading v${asset.version}..."
                    )
                )
            }
            OtaUpdater.downloadAndVerifyApk(getApplication(), asset) { dl, total, pct ->
                _uiState.update {
                    it.copy(
                        otaState = it.otaState.copy(
                            downloadedBytes = dl,
                            totalBytes = total,
                            percent = pct
                        )
                    )
                }
            }.onSuccess { file ->
                _uiState.update {
                    it.copy(
                        otaState = it.otaState.copy(
                            status = "ready",
                            apkPath = file.absolutePath,
                            percent = 100,
                            error = null,
                            message = "v${asset.version} downloaded and SHA-256 verified. Tap Install."
                        )
                    )
                }
            }.onFailure { err ->
                _uiState.update {
                    it.copy(
                        otaState = it.otaState.copy(
                            status = "error",
                            error = err.message ?: "Download failed"
                        )
                    )
                }
            }
        }
    }

    fun cancelOtaDownload() {
        otaDownloadJob?.cancel()
        _uiState.update {
            it.copy(
                otaState = it.otaState.copy(
                    status = if (it.otaState.latest != null) "available" else "idle",
                    message = "Download cancelled."
                )
            )
        }
    }

    fun installDownloadedUpdate() {
        val path = _uiState.value.otaState.apkPath ?: return
        val file = File(path)
        if (!file.exists()) {
            _uiState.update { it.copy(otaState = it.otaState.copy(status = "error", error = "Update APK file missing.")) }
            return
        }
        OtaUpdater.launchApkInstaller(getApplication(), file)
            .onSuccess { msg ->
                _uiState.update { it.copy(otaState = it.otaState.copy(message = msg, error = null)) }
            }
            .onFailure { err ->
                _uiState.update { it.copy(otaState = it.otaState.copy(error = err.message ?: "Installer launch failed")) }
            }
    }

    fun saveOtaPrefs(autoCheck: Boolean, autoDownload: Boolean, manifestUrl: String) {
        val cleanUrl = manifestUrl.trim().ifEmpty { DEFAULT_OTA_MANIFEST_URL }
        otaPrefs.edit()
            .putBoolean("autoCheck", autoCheck)
            .putBoolean("autoDownload", autoDownload)
            .putString("manifestUrl", cleanUrl)
            .apply()
        _uiState.update {
            it.copy(
                otaState = it.otaState.copy(
                    autoCheck = autoCheck,
                    autoDownload = autoDownload,
                    manifestUrl = cleanUrl
                )
            )
        }
    }

    private fun updateAssistantMessage(id: String, text: String, blocks: List<String>) {
        _uiState.update { st ->
            st.copy(
                messages = st.messages.map { m ->
                    if (m.id == id) m.copy(content = text, codeBlocks = blocks) else m
                }
            )
        }
    }
}
