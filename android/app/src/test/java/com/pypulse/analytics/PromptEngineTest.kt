package com.pypulse.analytics

import com.pypulse.analytics.agent.PromptEngine
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class PromptEngineTest {
    @Test
    fun extractPythonBlocks_parsesFencedCode() {
        val md = """
            Here is your analysis:
            ```python
            import pandas as pd
            print("ok")
            ```
        """.trimIndent()
        val blocks = PromptEngine.extractPythonBlocks(md)
        assertEquals(1, blocks.size)
        assertTrue(blocks[0].contains("import pandas as pd"))
    }

    @Test
    fun buildSystemPrompt_includesDatasetSchema() {
        val prompt = PromptEngine.buildSystemPrompt(listOf("sales.csv" to "{\"rows\":10}"))
        assertTrue(prompt.contains("sales.csv"))
        assertTrue(prompt.contains("plt.show()"))
        assertTrue(prompt.contains("utility_analytics"))
    }

    @Test
    fun resolveThinkingMode_andStripThinkTags_workCorrectly() {
        assertEquals("fast", PromptEngine.resolveThinkingMode("Qwen3-4B-Q4_K_M.gguf", isMobile = true))
        assertEquals("thinking", PromptEngine.resolveThinkingMode("Qwen3-4B-Q4_K_M.gguf", isMobile = false))
        assertEquals("fast", PromptEngine.resolveThinkingMode("Qwen3-1.7B-Q4_K_M.gguf", isMobile = false))
        assertEquals("standard", PromptEngine.resolveThinkingMode("qwen2.5-coder-1.5b.gguf", isMobile = true))

        val reply = "<think>\n```python\nbad()\n```\n</think>\n```python\nprint(123)\n```"
        val blocks = PromptEngine.extractPythonBlocks(reply)
        assertEquals(listOf("print(123)"), blocks)

        val fastSys = PromptEngine.buildSystemPrompt(emptyList(), thinkingMode = "fast")
        assertTrue(fastSys.contains("/no_think"))
    }
}
