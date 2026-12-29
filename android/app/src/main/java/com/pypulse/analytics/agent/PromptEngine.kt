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
        sb.appendLine("2. Load datasets directly by relative filename from the workspace directory, e.g. pd.read_csv('retail_sales.csv').")
        sb.appendLine("3. Always call plt.tight_layout() and plt.show() for plots so the app captures and displays them.")
        sb.appendLine("4. Print concise numeric tables and insights to stdout.")
        sb.appendLine("5. Only reference columns present in the schemas below.")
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
