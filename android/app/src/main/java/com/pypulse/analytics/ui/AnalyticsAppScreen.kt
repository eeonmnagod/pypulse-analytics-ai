package com.pypulse.analytics.ui

import android.graphics.BitmapFactory
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.Chat
import androidx.compose.material.icons.filled.Analytics
import androidx.compose.material.icons.filled.Bolt
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.Code
import androidx.compose.material.icons.filled.Delete
import androidx.compose.material.icons.filled.Download
import androidx.compose.material.icons.filled.Memory
import androidx.compose.material.icons.filled.PlayArrow
import androidx.compose.material.icons.filled.Share
import androidx.compose.material.icons.filled.Stop
import androidx.compose.material.icons.filled.Storage
import androidx.compose.material.icons.filled.UploadFile
import androidx.compose.material3.AssistChip
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.Checkbox
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilterChip
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.NavigationBar
import androidx.compose.material3.NavigationBarItem
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.pypulse.analytics.agent.AnalyticsViewModel
import com.pypulse.analytics.agent.ChatMessage
import com.pypulse.analytics.agent.InferenceBackend
import com.pypulse.analytics.agent.TouSlot
import com.pypulse.analytics.llm.ModelCatalog
import java.io.File

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun AnalyticsAppScreen(viewModel: AnalyticsViewModel) {
    val state by viewModel.uiState.collectAsState()
    var selectedTab by remember { mutableIntStateOf(0) }
    var showOtaDialog by remember { mutableStateOf(false) }

    Scaffold(
        topBar = {
            TopAppBar(
                colors = TopAppBarDefaults.topAppBarColors(
                    containerColor = MaterialTheme.colorScheme.surface
                ),
                title = {
                    Column {
                        Text("PyPulse Analytics AI", fontWeight = FontWeight.Bold, fontSize = 17.sp)
                        val modeTag = if (state.thinkingMode == "fast") " • Fast" else ""
                        val subtitle = when {
                            state.modelLoading -> "Loading model..."
                            state.backend == InferenceBackend.LAN_ENDPOINT -> "LAN: ${state.lanModelName}$modeTag"
                            state.activeModelName != null -> "Local: ${state.activeModelName}$modeTag"
                            else -> "v${state.otaState.currentVersion} • No model loaded"
                        }
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            val dotColor = if (state.activeModelName != null || state.backend == InferenceBackend.LAN_ENDPOINT)
                                Color(0xFF22C55E) else Color(0xFFF59E0B)
                            Box(modifier = Modifier.size(8.dp).clip(CircleShape).background(dotColor))
                            Spacer(Modifier.width(6.dp))
                            Text(subtitle, fontSize = 11.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                    }
                },
                actions = {
                    val hasUpdate = state.otaState.status == "available" || state.otaState.status == "ready"
                    OutlinedButton(onClick = { showOtaDialog = true }) {
                        if (hasUpdate) {
                            Box(modifier = Modifier.size(8.dp).clip(CircleShape).background(Color(0xFF22C55E)))
                            Spacer(Modifier.width(5.dp))
                            Text("Update", fontSize = 11.sp)
                        } else {
                            Text("OTA", fontSize = 11.sp)
                        }
                    }
                    Spacer(Modifier.width(8.dp))
                }
            )
        },
        bottomBar = {
            NavigationBar(containerColor = MaterialTheme.colorScheme.surface) {
                NavigationBarItem(
                    selected = selectedTab == 0,
                    onClick = { selectedTab = 0 },
                    icon = { Icon(Icons.AutoMirrored.Filled.Chat, contentDescription = "Agent") },
                    label = { Text("Agent", fontSize = 11.sp) }
                )
                NavigationBarItem(
                    selected = selectedTab == 1,
                    onClick = { selectedTab = 1 },
                    icon = { Icon(Icons.Default.Code, contentDescription = "Sandbox") },
                    label = { Text("Code", fontSize = 11.sp) }
                )
                NavigationBarItem(
                    selected = selectedTab == 2,
                    onClick = { selectedTab = 2 },
                    icon = { Icon(Icons.Default.Storage, contentDescription = "Data") },
                    label = { Text("Data", fontSize = 11.sp) }
                )
                NavigationBarItem(
                    selected = selectedTab == 3,
                    onClick = { selectedTab = 3 },
                    icon = { Icon(Icons.Default.Bolt, contentDescription = "Utility") },
                    label = { Text("Utility", fontSize = 11.sp) }
                )
                NavigationBarItem(
                    selected = selectedTab == 4,
                    onClick = { selectedTab = 4 },
                    icon = { Icon(Icons.Default.Memory, contentDescription = "Models") },
                    label = { Text("Models", fontSize = 11.sp) }
                )
            }
        }
    ) { padding ->
        Column(
            modifier = Modifier
                .fillMaxSize()
                .padding(padding)
                .background(MaterialTheme.colorScheme.background)
        ) {
            if (state.hotPatchState.reloadRequired) {
                Card(
                    colors = CardDefaults.cardColors(containerColor = Color(0xFF132238)),
                    modifier = Modifier.fillMaxWidth().padding(horizontal = 10.dp, vertical = 6.dp)
                ) {
                    Row(
                        modifier = Modifier.fillMaxWidth().padding(horizontal = 10.dp, vertical = 6.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.SpaceBetween
                    ) {
                        Text(
                            state.hotPatchState.message ?: "Hot-patch ready to apply.",
                            fontSize = 12.sp,
                            modifier = Modifier.weight(1f)
                        )
                        TextButton(onClick = viewModel::applyHotPatch) { Text("Reload") }
                        IconButton(onClick = viewModel::dismissHotPatchToast) {
                            Icon(Icons.Default.Close, contentDescription = "Dismiss", modifier = Modifier.size(16.dp))
                        }
                    }
                }
            }
            Box(modifier = Modifier.weight(1f).fillMaxWidth()) {
                when (selectedTab) {
                    0 -> AgentTab(
                        viewModel = viewModel,
                        onOpenSandbox = { selectedTab = 1 },
                        onOpenModels = { selectedTab = 4 }
                    )
                    1 -> SandboxTab(viewModel = viewModel)
                    2 -> DatasetsTab(viewModel = viewModel)
                    3 -> UtilityTab(viewModel = viewModel, onOpenSandbox = { selectedTab = 1 })
                    4 -> ModelsTab(viewModel = viewModel)
                }
            }
        }
    }

    if (showOtaDialog) {
        OtaUpdateDialog(viewModel = viewModel, onDismiss = { showOtaDialog = false })
    }
}

@Composable
private fun AgentTab(
    viewModel: AnalyticsViewModel,
    onOpenSandbox: () -> Unit,
    onOpenModels: () -> Unit
) {
    val state by viewModel.uiState.collectAsState()
    var inputText by remember { mutableStateOf("") }

    Column(modifier = Modifier.fillMaxSize()) {
        // Quick dataset chips & starter actions
        LazyRow(
            modifier = Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 6.dp),
            horizontalArrangement = Arrangement.spacedBy(8.dp)
        ) {
            if (state.activeModelName == null && state.backend == InferenceBackend.ON_DEVICE_GGUF) {
                item {
                    AssistChip(
                        onClick = onOpenModels,
                        label = { Text("Load Open-Weights Model") },
                        leadingIcon = { Icon(Icons.Default.Download, null, Modifier.size(16.dp)) }
                    )
                }
            }
            item {
                AssistChip(
                    onClick = { viewModel.newChat() },
                    label = { Text("New Chat") }
                )
            }
            item {
                AssistChip(
                    onClick = {
                        viewModel.sendPrompt("Perform exploratory data analysis on the selected dataset: print summary stats and plot top insights with matplotlib.")
                    },
                    label = { Text("EDA & Plot") },
                    leadingIcon = { Icon(Icons.Default.Analytics, null, Modifier.size(16.dp)) }
                )
            }
            item {
                AssistChip(
                    onClick = {
                        viewModel.sendPrompt("Use utility_analytics.analyze_load_survey on the selected load-survey file with Indian TOD slots, print MD, Load Factor, TOU breakdown, missing-interval and zero-phase alerts, and plot charts.")
                    },
                    label = { Text("TOU Profile") },
                    leadingIcon = { Icon(Icons.Default.Bolt, null, Modifier.size(16.dp)) }
                )
            }
            item {
                AssistChip(
                    onClick = {
                        viewModel.sendPrompt("Compute numeric correlations, fit a linear regression, print R^2 and RMSE, and plot actual vs predicted.")
                    },
                    label = { Text("Regression") }
                )
            }
            item {
                AssistChip(
                    onClick = {
                        viewModel.sendPrompt("Detect outliers/anomalies using z-score > 2.5, print anomalous rows, and highlight them on a chart.")
                    },
                    label = { Text("Anomalies") }
                )
            }
        }

        LazyColumn(
            modifier = Modifier.weight(1f).padding(horizontal = 12.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp)
        ) {
            items(state.messages, key = { it.id }) { msg ->
                MessageCard(
                    msg = msg,
                    onRunCode = { code ->
                        viewModel.runPython(code)
                        onOpenSandbox()
                    },
                    onEditCode = { code ->
                        viewModel.updateEditorCode(code)
                        onOpenSandbox()
                    }
                )
            }
            item { Spacer(Modifier.height(6.dp)) }
        }

        Column(
            modifier = Modifier
                .fillMaxWidth()
                .background(MaterialTheme.colorScheme.surface)
                .padding(10.dp)
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically
            ) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Checkbox(checked = state.autoRun, onCheckedChange = viewModel::setAutoRun)
                    Text("Auto-run", fontSize = 12.sp)
                    Spacer(Modifier.width(8.dp))
                    Checkbox(checked = state.autoFix, onCheckedChange = viewModel::setAutoFix)
                    Text("Auto-fix", fontSize = 12.sp)
                }
                Text(
                    "Data: ${state.selectedDatasets.joinToString().ifEmpty { "None" }}",
                    fontSize = 11.sp,
                    color = MaterialTheme.colorScheme.onSurfaceVariant
                )
            }
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically
            ) {
                OutlinedTextField(
                    value = inputText,
                    onValueChange = { inputText = it },
                    modifier = Modifier.weight(1f),
                    placeholder = { Text("Ask for Python analytics or plots...") },
                    maxLines = 3
                )
                Spacer(Modifier.width(8.dp))
                if (state.isGenerating) {
                    IconButton(onClick = viewModel::stopGeneration) {
                        Icon(Icons.Default.Stop, contentDescription = "Stop", tint = MaterialTheme.colorScheme.error)
                    }
                } else {
                    Button(onClick = {
                        val txt = inputText
                        inputText = ""
                        viewModel.sendPrompt(txt)
                    }) {
                        Text("Send")
                    }
                }
            }
        }
    }
}

@Composable
private fun MessageCard(
    msg: ChatMessage,
    onRunCode: (String) -> Unit,
    onEditCode: (String) -> Unit
) {
    val bg = when (msg.role) {
        "user" -> Color(0xFF1E293B)
        "system" -> Color(0xFF132238)
        "execution" -> if ((msg.executionResult?.exitCode ?: 0) != 0) Color(0xFF2D161A) else Color(0xFF111D18)
        else -> MaterialTheme.colorScheme.surface
    }
    Card(
        colors = CardDefaults.cardColors(containerColor = bg),
        modifier = Modifier.fillMaxWidth().border(1.dp, Color(0xFF30363D), RoundedCornerShape(10.dp))
    ) {
        Column(modifier = Modifier.padding(12.dp)) {
            Text(
                msg.role.uppercase(),
                fontSize = 10.sp,
                fontWeight = FontWeight.Bold,
                color = MaterialTheme.colorScheme.onSurfaceVariant
            )
            Spacer(Modifier.height(4.dp))
            if (msg.content.isNotEmpty()) {
                Text(msg.content, fontSize = 13.sp)
            }
            msg.codeBlocks.forEach { code ->
                Spacer(Modifier.height(8.dp))
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .background(Color(0xFF0A0E14), RoundedCornerShape(8.dp))
                        .border(1.dp, Color(0xFF30363D), RoundedCornerShape(8.dp))
                        .padding(8.dp)
                ) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically
                    ) {
                        Text("python", fontSize = 11.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            OutlinedButton(onClick = { onEditCode(code) }) { Text("Edit", fontSize = 11.sp) }
                            Button(onClick = { onRunCode(code) }) { Text("Run", fontSize = 11.sp) }
                        }
                    }
                    Spacer(Modifier.height(4.dp))
                    Text(
                        code,
                        fontFamily = FontFamily.Monospace,
                        fontSize = 11.sp,
                        color = Color(0xFFDBEAFE)
                    )
                }
            }
            msg.executionResult?.let { res ->
                if (res.stdout.isNotBlank()) {
                    Spacer(Modifier.height(6.dp))
                    Text(
                        res.stdout.take(1500),
                        fontFamily = FontFamily.Monospace,
                        fontSize = 11.sp,
                        color = Color(0xFFD1FAE5)
                    )
                }
                if (res.stderr.isNotBlank()) {
                    Spacer(Modifier.height(6.dp))
                    Text(
                        res.stderr.take(1500),
                        fontFamily = FontFamily.Monospace,
                        fontSize = 11.sp,
                        color = Color(0xFFFCA5A5)
                    )
                }
                res.chartPaths.forEach { path ->
                    Spacer(Modifier.height(8.dp))
                    ChartImageCard(path)
                }
            }
        }
    }
}

@Composable
private fun ChartImageCard(path: String) {
    val bmp = remember(path) { BitmapFactory.decodeFile(path) }
    if (bmp != null) {
        Image(
            bitmap = bmp.asImageBitmap(),
            contentDescription = "Analytics Chart",
            modifier = Modifier
                .fillMaxWidth()
                .clip(RoundedCornerShape(8.dp))
                .background(Color.White)
                .padding(4.dp),
            contentScale = ContentScale.FillWidth
        )
    }
}

@Composable
private fun SandboxTab(viewModel: AnalyticsViewModel) {
    val state by viewModel.uiState.collectAsState()

    Column(
        modifier = Modifier
            .fillMaxSize()
            .verticalScroll(rememberScrollState())
            .padding(12.dp),
        verticalArrangement = Arrangement.spacedBy(10.dp)
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.SpaceBetween,
            verticalAlignment = Alignment.CenterVertically
        ) {
            Text("Python 3.12 Sandbox (NumPy / Pandas / Matplotlib)", fontWeight = FontWeight.Bold)
            Button(
                onClick = { viewModel.runPython(state.editorCode) },
                enabled = !state.isExecutingPython
            ) {
                if (state.isExecutingPython) {
                    CircularProgressIndicator(modifier = Modifier.size(16.dp), strokeWidth = 2.dp)
                } else {
                    Icon(Icons.Default.PlayArrow, null, Modifier.size(18.dp))
                }
                Spacer(Modifier.width(4.dp))
                Text("Run")
            }
        }

        OutlinedTextField(
            value = state.editorCode,
            onValueChange = viewModel::updateEditorCode,
            modifier = Modifier.fillMaxWidth().height(230.dp),
            textStyle = androidx.compose.ui.text.TextStyle(
                fontFamily = FontFamily.Monospace,
                fontSize = 12.sp
            )
        )

        state.lastExecution?.let { res ->
            Card(
                colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface),
                modifier = Modifier.fillMaxWidth()
            ) {
                Column(modifier = Modifier.padding(12.dp)) {
                    Text(
                        "Output (exit=${res.exitCode}, ${res.durationMs}ms)",
                        fontWeight = FontWeight.Bold,
                        fontSize = 12.sp
                    )
                    Spacer(Modifier.height(6.dp))
                    if (res.stdout.isNotBlank()) {
                        Text(res.stdout, fontFamily = FontFamily.Monospace, fontSize = 11.sp)
                    }
                    if (res.stderr.isNotBlank()) {
                        Text(res.stderr, fontFamily = FontFamily.Monospace, fontSize = 11.sp, color = MaterialTheme.colorScheme.error)
                    }
                    res.chartPaths.forEach { p ->
                        Spacer(Modifier.height(8.dp))
                        ChartImageCard(p)
                    }
                }
            }
        }
    }
}

@Composable
private fun DatasetsTab(viewModel: AnalyticsViewModel) {
    val state by viewModel.uiState.collectAsState()
    val picker = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) { uri ->
        if (uri != null) viewModel.importDatasetUri(uri)
    }

    Column(
        modifier = Modifier
            .fillMaxSize()
            .verticalScroll(rememberScrollState())
            .padding(12.dp),
        verticalArrangement = Arrangement.spacedBy(10.dp)
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.SpaceBetween,
            verticalAlignment = Alignment.CenterVertically
        ) {
            Text("Workspace Datasets", fontWeight = FontWeight.Bold, fontSize = 16.sp)
            Button(onClick = { picker.launch(arrayOf("text/*", "application/json", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", "*/*")) }) {
                Icon(Icons.Default.UploadFile, null, Modifier.size(16.dp))
                Spacer(Modifier.width(4.dp))
                Text("Import File")
            }
        }

        state.datasets.forEach { ds ->
            val checked = ds.name in state.selectedDatasets
            Card(
                colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface),
                modifier = Modifier.fillMaxWidth().clickable { viewModel.inspectDataset(ds.name) }
            ) {
                Row(
                    modifier = Modifier.fillMaxWidth().padding(10.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.SpaceBetween
                ) {
                    Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.weight(1f)) {
                        Checkbox(checked = checked, onCheckedChange = { viewModel.toggleDatasetSelection(ds.name) })
                        Column {
                            Text(ds.name, fontWeight = FontWeight.SemiBold, fontSize = 13.sp)
                            Text("${ds.sizeBytes / 1024 + 1} KB", fontSize = 11.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                    }
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        OutlinedButton(onClick = { viewModel.inspectDataset(ds.name) }) {
                            Text("Schema", fontSize = 11.sp)
                        }
                        IconButton(onClick = { viewModel.deleteDataset(ds.name) }) {
                            Icon(Icons.Default.Delete, contentDescription = "Delete", tint = MaterialTheme.colorScheme.error, modifier = Modifier.size(18.dp))
                        }
                    }
                }
            }
        }

        state.inspectedSchema?.let { schema ->
            if (schema.ok) {
                Card(
                    colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surfaceVariant),
                    modifier = Modifier.fillMaxWidth()
                ) {
                    Column(modifier = Modifier.padding(12.dp)) {
                        Text("${schema.fileName} (${schema.rows} rows × ${schema.cols} cols)", fontWeight = FontWeight.Bold)
                        Spacer(Modifier.height(6.dp))
                        schema.columns.forEach { c ->
                            Text(
                                "• ${c.name} [${c.dtype}] — nulls=${c.nulls}, unique=${c.unique}, ex: ${c.samples.joinToString()}",
                                fontSize = 12.sp
                            )
                        }
                        if (schema.previewRows.isNotEmpty()) {
                            Spacer(Modifier.height(8.dp))
                            Text("Preview:", fontWeight = FontWeight.SemiBold, fontSize = 12.sp)
                            Column(modifier = Modifier.horizontalScroll(rememberScrollState())) {
                                Text(schema.previewHeaders.joinToString(" | "), fontFamily = FontFamily.Monospace, fontSize = 11.sp, fontWeight = FontWeight.Bold)
                                schema.previewRows.forEach { r ->
                                    Text(r.joinToString(" | "), fontFamily = FontFamily.Monospace, fontSize = 11.sp)
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun UtilityTab(viewModel: AnalyticsViewModel, onOpenSandbox: () -> Unit) {
    val state by viewModel.uiState.collectAsState()
    val ds = state.driveState
    var clientId by remember(ds.clientId) { mutableStateOf(ds.clientId) }
    var clientSecret by remember { mutableStateOf("") }
    var folderId by remember(ds.folderId) { mutableStateOf(ds.folderId) }
    var driveQuery by remember { mutableStateOf("") }
    var dateFrom by remember { mutableStateOf("") }
    var dateTo by remember { mutableStateOf("") }
    var usePrimary by remember { mutableStateOf(true) }
    var includeSecondary by remember { mutableStateOf(false) }

    var localDataset by remember(state.datasets) {
        mutableStateOf(state.selectedDatasets.firstOrNull() ?: state.datasets.firstOrNull()?.name ?: "")
    }
    var localMaster by remember(state.datasets) {
        mutableStateOf(state.datasets.firstOrNull { it.name.lowercase().contains("feeder master") }?.name ?: "")
    }
    var localMsn by remember { mutableStateOf("") }
    var localFeeder by remember { mutableStateOf("") }

    Column(
        modifier = Modifier
            .fillMaxSize()
            .verticalScroll(rememberScrollState())
            .padding(12.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp)
    ) {
        // Google Drive OAuth & MSN/Feeder Code Lookup Card
        Card(colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface)) {
            Column(modifier = Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text("Google Drive Load Survey Lookup", fontWeight = FontWeight.Bold, fontSize = 15.sp)
                Text(
                    if (ds.signedIn) "Connected as ${ds.email.ifBlank { "Google account" }}"
                    else "Create a Desktop OAuth 2.0 Client ID in Google Cloud Console (enable Google Drive API) and sign in.",
                    fontSize = 12.sp,
                    color = if (ds.signedIn) Color(0xFF4ADE80) else MaterialTheme.colorScheme.onSurfaceVariant
                )
                ds.statusMessage?.let { Text(it, fontSize = 11.sp, color = MaterialTheme.colorScheme.secondary) }
                ds.error?.let { Text(it, fontSize = 11.sp, color = MaterialTheme.colorScheme.error) }

                OutlinedTextField(
                    value = clientId,
                    onValueChange = { clientId = it },
                    label = { Text("Desktop OAuth Client ID") },
                    modifier = Modifier.fillMaxWidth(),
                    singleLine = true
                )
                OutlinedTextField(
                    value = clientSecret,
                    onValueChange = { clientSecret = it },
                    label = { Text(if (ds.hasClientSecret) "Client Secret (saved — leave blank)" else "Client Secret (optional)") },
                    visualTransformation = PasswordVisualTransformation(),
                    modifier = Modifier.fillMaxWidth(),
                    singleLine = true
                )
                OutlinedTextField(
                    value = folderId,
                    onValueChange = { folderId = it },
                    label = { Text("Drive Folder ID / URL") },
                    modifier = Modifier.fillMaxWidth(),
                    singleLine = true
                )
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    OutlinedButton(onClick = { viewModel.saveDriveConfig(clientId, clientSecret, clientSecret.isBlank(), folderId); clientSecret = "" }) {
                        Text("Save", fontSize = 12.sp)
                    }
                    if (ds.signedIn) {
                        OutlinedButton(onClick = viewModel::driveSignOut) { Text("Sign Out", fontSize = 12.sp) }
                        Button(onClick = viewModel::driveSyncMaster, enabled = !ds.busy) { Text("Sync Master", fontSize = 12.sp) }
                    } else {
                        Button(onClick = viewModel::driveSignIn, enabled = !ds.authPending) {
                            Text(if (ds.authPending) "Waiting..." else "Sign in Google", fontSize = 12.sp)
                        }
                    }
                }

                if (ds.masterTotalFeeders > 0) {
                    Text(
                        "Master Index: ${ds.masterTotalFeeders} feeders (${ds.masterOffice}) • ${ds.masterSourceFile}",
                        fontSize = 11.sp,
                        color = MaterialTheme.colorScheme.onSurfaceVariant
                    )
                }

                OutlinedTextField(
                    value = driveQuery,
                    onValueChange = {
                        driveQuery = it
                        viewModel.driveSearchMaster(it)
                    },
                    label = { Text("MSN or Feeder Code (e.g. 7146 or BS12775441)") },
                    modifier = Modifier.fillMaxWidth(),
                    singleLine = true
                )
                ds.searchMatches.take(5).forEach { m ->
                    Text(
                        "${m.feederCode} • ${m.msn} — ${m.feederName} (${m.substationName}, MF=${m.mf})",
                        fontSize = 11.sp,
                        color = MaterialTheme.colorScheme.primary,
                        modifier = Modifier
                            .fillMaxWidth()
                            .clickable { driveQuery = m.feederCode.ifBlank { m.msn } }
                            .padding(vertical = 2.dp)
                    )
                }
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    OutlinedTextField(
                        value = dateFrom,
                        onValueChange = { dateFrom = it },
                        label = { Text("From YYYY-MM-DD") },
                        modifier = Modifier.weight(1f),
                        singleLine = true
                    )
                    OutlinedTextField(
                        value = dateTo,
                        onValueChange = { dateTo = it },
                        label = { Text("To YYYY-MM-DD") },
                        modifier = Modifier.weight(1f),
                        singleLine = true
                    )
                }
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.SpaceBetween, modifier = Modifier.fillMaxWidth()) {
                    Text("Primary values (× Mf / i-mf / v-mf)", fontSize = 12.sp)
                    Switch(checked = usePrimary, onCheckedChange = { usePrimary = it })
                }
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.SpaceBetween, modifier = Modifier.fillMaxWidth()) {
                    Text("Include raw secondary columns", fontSize = 12.sp)
                    Switch(checked = includeSecondary, onCheckedChange = { includeSecondary = it })
                }
                Button(
                    onClick = { viewModel.driveRunReport(driveQuery, dateFrom, dateTo, usePrimary, includeSecondary) },
                    enabled = ds.signedIn && !ds.busy && !state.utilityBusy,
                    modifier = Modifier.fillMaxWidth()
                ) {
                    Text(if (ds.busy) "Searching Drive..." else "Find Drive Files & Generate Report")
                }
            }
        }

        // 1-Click Offline Load Profile & TOU Card
        var showSlotEditor by remember { mutableStateOf(false) }
        Card(colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface)) {
            Column(modifier = Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text("1-Click Load Profile & TOU (Offline)", fontWeight = FontWeight.Bold, fontSize = 15.sp)
                Text(
                    "Slots: " + state.touSlots.joinToString { "${it.name} ${it.start}-${it.end}" },
                    fontSize = 11.sp,
                    color = MaterialTheme.colorScheme.onSurfaceVariant
                )
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    OutlinedButton(onClick = { showSlotEditor = !showSlotEditor }) {
                        Text(if (showSlotEditor) "Hide Slots" else "Edit Slots", fontSize = 11.sp)
                    }
                    OutlinedButton(onClick = viewModel::resetTouSlots) {
                        Text("Reset Indian TOD", fontSize = 11.sp)
                    }
                }
                if (showSlotEditor) {
                    state.touSlots.forEachIndexed { idx, slot ->
                        var sName by remember(slot) { mutableStateOf(slot.name) }
                        var sStart by remember(slot) { mutableStateOf(slot.start) }
                        var sEnd by remember(slot) { mutableStateOf(slot.end) }
                        Row(horizontalArrangement = Arrangement.spacedBy(6.dp), modifier = Modifier.fillMaxWidth()) {
                            OutlinedTextField(value = sName, onValueChange = { sName = it }, label = { Text("Slot") }, modifier = Modifier.weight(1.2f), singleLine = true)
                            OutlinedTextField(value = sStart, onValueChange = { sStart = it }, label = { Text("Start") }, modifier = Modifier.weight(1f), singleLine = true)
                            OutlinedTextField(value = sEnd, onValueChange = { sEnd = it }, label = { Text("End") }, modifier = Modifier.weight(1f), singleLine = true)
                            TextButton(onClick = {
                                val next = state.touSlots.toMutableList()
                                next[idx] = TouSlot(sName.trim().ifBlank { "Normal" }, sStart.trim(), sEnd.trim())
                                viewModel.saveTouSlots(next)
                            }) { Text("Save", fontSize = 11.sp) }
                        }
                    }
                }
                OutlinedTextField(
                    value = localDataset,
                    onValueChange = { localDataset = it },
                    label = { Text("Workspace Load Survey File") },
                    modifier = Modifier.fillMaxWidth(),
                    singleLine = true
                )
                OutlinedTextField(
                    value = localMaster,
                    onValueChange = { localMaster = it },
                    label = { Text("Feeder Master File (optional)") },
                    modifier = Modifier.fillMaxWidth(),
                    singleLine = true
                )
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    OutlinedTextField(value = localMsn, onValueChange = { localMsn = it }, label = { Text("MSN (opt)") }, modifier = Modifier.weight(1f), singleLine = true)
                    OutlinedTextField(value = localFeeder, onValueChange = { localFeeder = it }, label = { Text("Feeder (opt)") }, modifier = Modifier.weight(1f), singleLine = true)
                }
                Button(
                    onClick = {
                        viewModel.runLocalTouReport(
                            datasetName = localDataset,
                            masterName = localMaster,
                            msn = localMsn,
                            feederCode = localFeeder,
                            dateFrom = dateFrom,
                            dateTo = dateTo,
                            usePrimary = usePrimary,
                            includeSecondary = includeSecondary
                        )
                    },
                    enabled = !state.utilityBusy && localDataset.isNotBlank(),
                    modifier = Modifier.fillMaxWidth()
                ) {
                    Text(if (state.utilityBusy) "Computing..." else "Run Load Profile & TOU Report")
                }
                state.utilityError?.let { Text(it, fontSize = 12.sp, color = MaterialTheme.colorScheme.error) }
            }
        }

        // Report Output Card
        state.utilityReport?.let { rep ->
            Card(colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surfaceVariant)) {
                Column(modifier = Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                    Text(rep.title, fontWeight = FontWeight.Bold, fontSize = 15.sp)
                    Text(rep.subtitle, fontSize = 11.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    rep.kpis.chunked(2).forEach { pair ->
                        Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            pair.forEach { (k, v) ->
                                Column(
                                    modifier = Modifier
                                        .weight(1f)
                                        .background(Color(0xFF0A0E14), RoundedCornerShape(6.dp))
                                        .padding(8.dp)
                                ) {
                                    Text(k, fontSize = 10.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                                    Text(v, fontWeight = FontWeight.Bold, fontSize = 13.sp)
                                }
                            }
                        }
                    }
                    Spacer(Modifier.height(4.dp))
                    Text("TOU Breakdown:", fontWeight = FontWeight.SemiBold, fontSize = 12.sp)
                    rep.touRows.forEach { Text("• $it", fontSize = 11.sp, fontFamily = FontFamily.Monospace) }
                    if (rep.alerts.isNotEmpty()) {
                        Spacer(Modifier.height(4.dp))
                        Text("Alerts:", fontWeight = FontWeight.SemiBold, fontSize = 12.sp)
                        rep.alerts.forEach { Text(it, fontSize = 11.sp, color = Color(0xFFFBBF24)) }
                    }
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        if (rep.xlsxPath.isNotBlank()) {
                            Button(onClick = { viewModel.shareOutputFile(rep.xlsxPath, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet") }) {
                                Icon(Icons.Default.Share, null, Modifier.size(14.dp))
                                Spacer(Modifier.width(4.dp))
                                Text(".xlsx", fontSize = 11.sp)
                            }
                        }
                        if (rep.jsonPath.isNotBlank()) {
                            OutlinedButton(onClick = { viewModel.shareOutputFile(rep.jsonPath, "application/json") }) {
                                Text(".json", fontSize = 11.sp)
                            }
                        }
                        OutlinedButton(onClick = onOpenSandbox) { Text("Edit Code", fontSize = 11.sp) }
                    }
                    rep.chartPaths.forEach { p ->
                        Spacer(Modifier.height(6.dp))
                        ChartImageCard(p)
                    }
                }
            }
        }
    }
}

@Composable
private fun ModelsTab(viewModel: AnalyticsViewModel) {
    val state by viewModel.uiState.collectAsState()
    val ggufPicker = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) { uri ->
        if (uri != null) viewModel.importGgufUri(uri)
    }

    Column(
        modifier = Modifier
            .fillMaxSize()
            .verticalScroll(rememberScrollState())
            .padding(12.dp),
        verticalArrangement = Arrangement.spacedBy(10.dp)
    ) {
        Text("Local Open-Weights Model Engine", fontWeight = FontWeight.Bold, fontSize = 16.sp)

        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            FilterChip(
                selected = state.backend == InferenceBackend.ON_DEVICE_GGUF,
                onClick = { viewModel.setBackend(InferenceBackend.ON_DEVICE_GGUF) },
                label = { Text("On-Device llama.cpp (Offline)") }
            )
            FilterChip(
                selected = state.backend == InferenceBackend.LAN_ENDPOINT,
                onClick = { viewModel.setBackend(InferenceBackend.LAN_ENDPOINT) },
                label = { Text("LAN Laptop / Ollama") }
            )
        }

        state.modelError?.let { err ->
            Text(err, color = MaterialTheme.colorScheme.error, fontSize = 12.sp)
        }

        if (state.modelLoading) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp)
                Spacer(Modifier.width(8.dp))
                Text("Loading GGUF into RAM...")
            }
        }

        if (state.backend == InferenceBackend.LAN_ENDPOINT) {
            var url by remember(state.lanUrl) { mutableStateOf(state.lanUrl) }
            var mdl by remember(state.lanModelName) { mutableStateOf(state.lanModelName) }
            Card(colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface)) {
                Column(modifier = Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text("Connect to Laptop Ollama / llama-server on Wi-Fi", fontWeight = FontWeight.SemiBold)
                    OutlinedTextField(value = url, onValueChange = { url = it }, label = { Text("Server URL") }, modifier = Modifier.fillMaxWidth())
                    OutlinedTextField(value = mdl, onValueChange = { mdl = it }, label = { Text("Model Name") }, modifier = Modifier.fillMaxWidth())
                    Button(onClick = { viewModel.setLanConfig(url, mdl) }) { Text("Save Endpoint") }
                }
            }
        } else {
            val dl = state.downloadProgress
            if (dl.active) {
                Card(colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surfaceVariant)) {
                    Column(modifier = Modifier.padding(12.dp)) {
                        Text("Downloading ${dl.modelId}: ${dl.percent}% (${dl.downloadedBytes / (1024 * 1024)} MB)")
                        Spacer(Modifier.height(6.dp))
                        LinearProgressIndicator(
                            progress = { (dl.percent / 100f).coerceIn(0f, 1f) },
                            modifier = Modifier.fillMaxWidth()
                        )
                        Spacer(Modifier.height(6.dp))
                        OutlinedButton(onClick = viewModel::cancelDownload) { Text("Cancel") }
                    }
                }
            }
            dl.error?.let {
                Text("Download error: $it", color = MaterialTheme.colorScheme.error, fontSize = 12.sp)
            }

            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically
            ) {
                Text("Hugging Face Open-Weights Catalog", fontWeight = FontWeight.SemiBold)
                OutlinedButton(onClick = { ggufPicker.launch(arrayOf("*/*")) }) {
                    Text("Pick .gguf File")
                }
            }

            val installedNames = state.localModels.map { it.name }.toSet()
            ModelCatalog.models.forEach { spec ->
                val isDownloaded = spec.fileName in installedNames
                val isLoaded = state.activeModelName == spec.fileName
                Card(colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface)) {
                    Column(modifier = Modifier.padding(12.dp)) {
                        Text(spec.name, fontWeight = FontWeight.Bold)
                        Text("${spec.sizeLabel} • ${spec.minRamLabel}", fontSize = 12.sp, color = MaterialTheme.colorScheme.secondary)
                        Text(spec.description, fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        Spacer(Modifier.height(8.dp))
                        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            if (isLoaded) {
                                OutlinedButton(onClick = viewModel::unloadModel) { Text("Unload") }
                            } else if (isDownloaded) {
                                val file = File(state.localModels.first { it.name == spec.fileName }.path)
                                Button(onClick = { viewModel.loadLocalModel(file.absolutePath, spec.fileName) }) {
                                    Text("Load Model")
                                }
                            } else {
                                Button(
                                    onClick = { viewModel.downloadCatalogModel(spec) },
                                    enabled = !dl.active
                                ) {
                                    Text("Download (${spec.sizeLabel})")
                                }
                            }
                        }
                    }
                }
            }

            val customModels = state.localModels.filter { lm -> ModelCatalog.models.none { it.fileName == lm.name } }
            customModels.forEach { lm ->
                Card(colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface)) {
                    Row(
                        modifier = Modifier.fillMaxWidth().padding(12.dp),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically
                    ) {
                        Column(modifier = Modifier.weight(1f)) {
                            Text(lm.name, fontWeight = FontWeight.Bold)
                            Text("${lm.sizeBytes / (1024 * 1024)} MB (Local)", fontSize = 12.sp)
                        }
                        if (state.activeModelName == lm.name) {
                            OutlinedButton(onClick = viewModel::unloadModel) { Text("Unload") }
                        } else {
                            Button(onClick = { viewModel.loadLocalModel(lm.path, lm.name) }) { Text("Load") }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun OtaUpdateDialog(viewModel: AnalyticsViewModel, onDismiss: () -> Unit) {
    val state by viewModel.uiState.collectAsState()
    val ota = state.otaState
    var autoCheck by remember(ota.autoCheck) { mutableStateOf(ota.autoCheck) }
    var autoDownload by remember(ota.autoDownload) { mutableStateOf(ota.autoDownload) }
    var manifestUrl by remember(ota.manifestUrl) { mutableStateOf(ota.manifestUrl) }

    androidx.compose.material3.AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text("GitHub OTA Updates", fontWeight = FontWeight.Bold) },
        text = {
            Column(
                modifier = Modifier.verticalScroll(rememberScrollState()),
                verticalArrangement = Arrangement.spacedBy(8.dp)
            ) {
                Text(
                    "Current: v${ota.currentVersion} (code ${ota.currentVersionCode}) • Status: ${ota.status}",
                    fontSize = 12.sp,
                    color = MaterialTheme.colorScheme.onSurfaceVariant
                )
                val hp = state.hotPatchState
                Text(
                    if (hp.appliedPatchVersion > 0) "Hot-patch: #${hp.appliedPatchVersion} active (${hp.status})" else "Hot-patch: Baseline bundled",
                    fontSize = 11.sp,
                    color = MaterialTheme.colorScheme.onSurfaceVariant
                )
                if (hp.appliedPatchVersion > 0) {
                    OutlinedButton(onClick = viewModel::rollbackHotPatch) { Text("Rollback Hot-Patch", fontSize = 11.sp) }
                }
                ota.message?.let { Text(it, fontSize = 13.sp) }
                ota.error?.let { Text(it, fontSize = 12.sp, color = MaterialTheme.colorScheme.error) }
                ota.latest?.takeIf { it.notes.isNotBlank() }?.let { asset ->
                    Text(
                        "v${asset.version}: ${asset.notes}",
                        fontSize = 12.sp,
                        color = MaterialTheme.colorScheme.secondary
                    )
                }
                if (ota.status == "downloading") {
                    LinearProgressIndicator(
                        progress = { (ota.percent / 100f).coerceIn(0f, 1f) },
                        modifier = Modifier.fillMaxWidth()
                    )
                    Text("${ota.percent}% (${ota.downloadedBytes / (1024 * 1024)} MB)", fontSize = 11.sp)
                    OutlinedButton(onClick = viewModel::cancelOtaDownload) { Text("Cancel Download") }
                }
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    OutlinedButton(
                        onClick = viewModel::checkForUpdates,
                        enabled = ota.status != "checking" && ota.status != "downloading"
                    ) {
                        Text("Check Now")
                    }
                    if (ota.status == "available") {
                        Button(onClick = viewModel::downloadUpdate) { Text("Download") }
                    }
                    if (ota.status == "ready") {
                        Button(onClick = viewModel::installDownloadedUpdate) { Text("Install APK") }
                    }
                }
                Spacer(Modifier.height(4.dp))
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically
                ) {
                    Text("Auto-check on startup", fontSize = 12.sp)
                    Switch(checked = autoCheck, onCheckedChange = { autoCheck = it })
                }
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically
                ) {
                    Text("Auto-download updates", fontSize = 12.sp)
                    Switch(checked = autoDownload, onCheckedChange = { autoDownload = it })
                }
                OutlinedTextField(
                    value = manifestUrl,
                    onValueChange = { manifestUrl = it },
                    label = { Text("Manifest URL") },
                    modifier = Modifier.fillMaxWidth(),
                    singleLine = true
                )
                OutlinedButton(onClick = { viewModel.saveOtaPrefs(autoCheck, autoDownload, manifestUrl) }) {
                    Text("Save OTA Settings")
                }
            }
        },
        confirmButton = {
            androidx.compose.material3.TextButton(onClick = onDismiss) { Text("Close") }
        }
    )
}

