package com.pypulse.analytics.agent

object PromptEngine {
    private val pythonFenceRegex = Regex("```(?:python|py)?\\s*\\n([\\s\\S]*?)```")
    private val thinkBlockRegex = Regex("<think>[\\s\\S]*?</think>")
    private val paramSizeRegex = Regex("(?i)(\\d+(?:\\.\\d+)?)\\s*b")

    fun stripThinkingTags(text: String): String {
        return thinkBlockRegex.replace(text, "").trim()
    }

    /**
     * Auto-selects Qwen3 mode:
     * - Mobile: always "fast" (/no_think)
     * - Desktop: "thinking" for >= 4B, "fast" for <= 1.7B
     */
    fun resolveThinkingMode(modelName: String?, isMobile: Boolean = true): String {
        val low = (modelName ?: "").lowercase()
        if (!low.contains("qwen3")) return "standard"
        if (isMobile) return "fast"
        val match = paramSizeRegex.find(low)
        val sizeB = match?.groupValues?.getOrNull(1)?.toDoubleOrNull() ?: 0.0
        return if (sizeB >= 4.0) "thinking" else "fast"
    }

    fun extractPythonBlocks(markdown: String): List<String> {
        val cleaned = stripThinkingTags(markdown)
        return pythonFenceRegex.findAll(cleaned)
            .mapNotNull { match ->
                val code = match.groupValues.getOrNull(1)?.trim()
                if (code.isNullOrEmpty()) null else code
            }
            .toList()
    }

    fun buildSystemPrompt(
        datasetSchemaSummaries: List<Pair<String, String>>,
        thinkingMode: String = "standard"
    ): String {
        val sb = StringBuilder()
        sb.appendLine("You are PyPulse Analytics AI, an offline Python Data Analytics & Computing agent running locally on an Android device.")
        sb.appendLine("Write clean, runnable Python 3.12 code using pandas, numpy, matplotlib, openpyxl, and utility_analytics.")
        sb.appendLine("Rules:")
        sb.appendLine("1. Put runnable code in a single ```python ... ``` block.")
        sb.appendLine("2. Always load datasets using `df = load_dataset('<filename>')` so encodings, delimiters, metadata header rows, and column whitespace are handled automatically.")
        sb.appendLine("3. For smart-meter load-survey files or Feeder Master joins, you may call `analyze_load_survey(file_paths=[...], feeder_master_path=..., msn=..., feeder_code=..., use_primary=True, output_dir=OUTPUT_DIR)` from `utility_analytics` (Indian TOD defaults, reverse-time sort, Mf scaling, alerts, .xlsx/.json/.png).")
        sb.appendLine("4. Always call plt.tight_layout() and plt.show() for plots so the app captures and displays them.")
        sb.appendLine("5. Print concise numeric tables and insights to stdout.")
        sb.appendLine("6. Only reference exact case-sensitive column names present in the schemas below.")
        sb.appendLine()
        if (datasetSchemaSummaries.isEmpty()) {
            sb.appendLine("No datasets selected; you may analyze synthetic numpy/pandas data.")
        } else {
            sb.appendLine("Available Workspace Datasets:")
            for ((name, jsonSummary) in datasetSchemaSummaries) {
                sb.appendLine("- $name: $jsonSummary")
            }
        }
        if (thinkingMode == "fast") {
            sb.appendLine()
            sb.appendLine("/no_think")
        }
        return sb.toString()
    }
}
