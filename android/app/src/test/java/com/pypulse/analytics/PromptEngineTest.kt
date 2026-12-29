package com.pypulse.analytics.agent

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class PromptEngineTest {
    @Test
    fun extractsMultiplePythonFences() {
        val md = """
            Here is the script:
            ```python
            import pandas as pd
            df = pd.read_csv("retail_sales.csv")
            print(df.head())
            ```
            And chart:
            ```py
            import matplotlib.pyplot as plt
            plt.plot([1, 2], [3, 4])
            plt.show()
            ```
        """.trimIndent()

        val blocks = PromptEngine.extractPythonBlocks(md)
        assertEquals(2, blocks.size)
        assertTrue(blocks[0].contains("pd.read_csv"))
        assertTrue(blocks[1].contains("plt.show()"))
    }

    @Test
    fun buildsDatasetAwareSystemPrompt() {
        val prompt = PromptEngine.buildSystemPrompt(
            listOf("retail_sales.csv" to """{"rows":48,"cols":9}""")
        )
        assertTrue(prompt.contains("retail_sales.csv"))
        assertTrue(prompt.contains("plt.show()"))
    }
}
