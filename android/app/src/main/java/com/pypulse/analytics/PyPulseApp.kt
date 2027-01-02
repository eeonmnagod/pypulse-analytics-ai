package com.pypulse.analytics

import android.app.Application
import com.chaquo.python.Python
import com.chaquo.python.android.AndroidPlatform
import com.pypulse.analytics.ota.HotPatchManager

class PyPulseApp : Application() {
    override fun onCreate() {
        super.onCreate()
        if (!Python.isStarted()) {
            Python.start(AndroidPlatform(this))
        }
        runCatching {
            HotPatchManager.installActivePatchOnSysPath(this)
        }
    }
}
