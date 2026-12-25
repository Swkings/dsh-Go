package com.wails.app

import com.wails.app.PetSprite.Motion
import org.json.JSONArray
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertThrows
import org.junit.Test

class PetSpriteTest {
    private fun action() = JSONObject(
        """
        {
            "size":86, "mood":"working", "paused":false, "pixelArt":true, "loop":true,
            "canvas":{"w":80,"h":40}, "box":{"x":7.5,"y":5,"w":46.25,"h":25},
            "frameW":185, "frameH":100, "cols":3,
            "frames":[{"i":4,"ms":40},{"i":4,"ms":70},{"i":0,"ms":90},{"i":4,"ms":60}]
        }
        """.trimIndent(),
    )

    private fun motion(data: JSONObject = action()) = Motion.parse(data.toString(), 560, 201)

    private fun Motion.cell(ms: Long) = cells[frameAt(ms)]
    private fun Motion.delay(ms: Long) = nextIn(frameAt(ms), ms)

    @Test fun variableHoldsLoopWithoutWakingOnRepeatedCells() {
        val m = motion()
        assertEquals("working", m.mood)
        assertEquals(4, m.cell(0))
        assertEquals(110L, m.delay(0))
        assertEquals(4, m.cell(109))
        assertEquals(0, m.cell(110))
        assertEquals(1L, m.delay(199))
        assertEquals(4, m.cell(200))
        assertEquals(170L, m.delay(200))
        assertEquals(4, m.cell(260))
        assertEquals(0, m.cell(260L * 100_000_000 + 110))
    }

    @Test fun staticAndOneShotFramesStopScheduling() {
        val paused = motion(action().put("paused", true))
        assertEquals(4, paused.cell(120))
        assertEquals(0L, paused.delay(120))
        val still = motion(action().put("frames", JSONArray("""[{"i":2,"ms":1},{"i":2,"ms":3}]""")))
        assertEquals(0L, still.delay(0))
        val once = motion(action().put("loop", false))
        assertEquals(0, once.cell(110))
        assertEquals(90L, once.delay(110))
        assertEquals(0L, once.delay(200))
        assertEquals(4, once.cell(370))
        assertEquals(0L, once.delay(370))
    }

    @Test fun paddedSheetAndFractionalBoxHaveIndependentCoordinates() {
        val m = motion(action().put("pixelArt", false))
        assertFalse(m.pixelArt)
        val cell = m.cell(0)
        val col = cell % m.cols
        val row = cell / m.cols
        assertEquals(185, m.column(col, 560))
        assertEquals(370, m.column(col + 1, 560))
        assertEquals(100, m.row(row, 201))
        assertEquals(200, m.row(row + 1, 201))
        assertEquals(7.5 / 80, m.left, 0.0)
        assertEquals(53.75 / 80, m.right, 0.0)
        assertEquals(5.0 / 40, m.top, 0.0)
        assertEquals(30.0 / 40, m.bottom, 0.0)
        assertEquals(172, m.pixels(m.canvasW, 320))
        assertEquals(86, m.pixels(m.canvasH, 320))
        val tall = motion(action().apply { getJSONObject("canvas").put("h", 160) })
        assertEquals(43, tall.pixels(tall.canvasW, 160))
        assertEquals(86, tall.pixels(tall.canvasH, 160))
    }

    @Test fun largeSheetsRoundAbsoluteCellEdgesAfterSampling() {
        val m = Motion.parse(action().put("cols", 22).toString(), 4070, 585)
        assertEquals(2, m.sampleSize())
        assertEquals(93, m.column(1, 2035))
        assertEquals(185, m.column(2, 2035))
        assertEquals(2035, m.column(22, 2035))
        assertEquals(1, motion().sampleSize())
        assertEquals(4, Motion.parse(action().toString(), 4096, 4096).sampleSize())
    }

    @Test fun invalidSheetsAndFramesCannotReachDrawing() {
        for (bad in listOf(
            action().put("frames", JSONArray()),
            action().put("cols", 4),
            action().put("frameH", 101),
            action().put("size", 0),
            action().apply { getJSONObject("canvas").put("w", 0) },
            action().apply { getJSONObject("box").put("h", -1) },
            action().apply { getJSONArray("frames").getJSONObject(0).put("ms", 0) },
            action().apply { getJSONArray("frames").getJSONObject(0).put("i", 6) },
            action().apply { getJSONArray("frames").getJSONObject(0).put("i", -1) },
            action().apply { getJSONArray("frames").getJSONObject(0).put("i", 1.5) },
        )) assertThrows(IllegalArgumentException::class.java) { motion(bad) }
        assertThrows(IllegalArgumentException::class.java) { Motion.parse("{", 10, 10) }
        assertThrows(IllegalArgumentException::class.java) { Motion.parse(action().toString(), -1, -1) }
    }
}
