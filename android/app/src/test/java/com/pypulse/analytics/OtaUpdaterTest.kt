package com.pypulse.analytics

import com.pypulse.analytics.ota.OtaUpdater
import org.junit.Assert.assertEquals
import org.junit.Test
import java.io.File

class OtaUpdaterTest {
    @Test
    fun computesExpectedSha256() {
        val tmp = File.createTempFile("pypulse_ota_test", ".bin")
        try {
            tmp.writeText("pypulse-ota-check", Charsets.UTF_8)
            val actual = OtaUpdater.computeSha256(tmp)
            assertEquals("646809a7cda50d634010846fe4cb32563512b3aa0e31fbe1d17b6ac1f52019b0", actual)
        } finally {
            tmp.delete()
        }
    }
}
