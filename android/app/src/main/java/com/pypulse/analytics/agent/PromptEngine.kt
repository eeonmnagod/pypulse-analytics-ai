package com.pypulse.analytics.agent

object PromptEngine {
    private val pythonFenceRegex = Regex("```(?:python|py)?\\s*\\n([\\s\\S]*?)```")

    fun extractPythonBlocks(markdown: String): List<String> {
        return pythonFenceRegex.findAll(markdown)
            .mapNotNull { match ->
                val code = match.groupValues.getOrNull(1)?.trim()
                if (code.isNullOrEmpty()) null else code
            }
            .toList()
    }

    fun buildSystemPrompt(datasetSchemaSummaries: List<Pair<String, String>>): String {
        val sb = StringBuilder()
        sb.appendLine("You are PyPulse Analytics AI, an offline Python Data Analytics & Computing agent running locally on an Android device.")
        sb.appendLine("Write clean, runnable Python 3.12 code using pandas, numpy, and matplotlib.")
        sb.appendLine("Rules:")
        sb.appendLine("1. Put runnable code in a single ```python ... ``` block.")
        sb.appendLine("2. Always load datasets using `df = load_dataset('<filename>')` so encodings, delimiters, metadata header rows, and column whitespace are handled automatically.")
        sb.appendLine("3. Always call plt.tight_layout() and plt.show() for plots so the app captures and displays them.")
        sb.appendLine("4. Print concise numeric tables and insights to stdout.")
        sb.appendLine("5. Only reference exact case-sensitive column names present in the schemas below.")
        sb.appendLine()
        if (datasetSchemaSummaries.isEmpty()) {
            sb.appendLine("No datasets selected; you may analyze synthetic numpy/pandas data.")
        } else {
            sb.appendLine("Available Workspace Datasets:")
            for ((name, jsonSummary) in datasetSchemaSummaries) {
                sb.appendLine("- $name: $jsonSummary")
            }
        }
        return sb.toString()
    }
}
