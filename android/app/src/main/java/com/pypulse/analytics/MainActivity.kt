package com.pypulse.analytics

import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.viewModels
import com.pypulse.analytics.agent.AnalyticsViewModel
import com.pypulse.analytics.ui.AnalyticsAppScreen
import com.pypulse.analytics.ui.PyPulseTheme

class MainActivity : ComponentActivity() {
    private val viewModel: AnalyticsViewModel by viewModels()

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        setContent {
            PyPulseTheme {
                AnalyticsAppScreen(viewModel = viewModel)
            }
        }
    }
}
