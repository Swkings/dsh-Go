package com.wails.app

import com.wails.app.CompanionWidget.Face
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class CompanionWidgetTest {
    @Test fun timedActivitiesOverrideTheLocalHourUntilExpiry() {
        assertEquals(Face.PLAY, Face.at("play", 101, 100, 23))
        assertEquals(Face.SNACK, Face.at("snack", 101, 100, 5))
        assertEquals(Face.REST, Face.at("rest", 101, 100, 14))
        assertEquals(Face.ASLEEP, Face.at("play", 100, 100, 23))
        assertEquals(Face.WAITING, Face.at("rest", 99, 100, 22))
    }

    @Test fun emptyAndIdleSnapshotsUseLocalDaylightBoundaries() {
        assertEquals(Face.ASLEEP, Face.at(null, 0, 100, 5))
        assertEquals(Face.WAITING, Face.at("idle", 100, 100, 6))
        assertEquals(Face.IDLE, Face.activity("idle"))
        assertNull(Face.activity("unrecognized"))
        assertEquals(Face.WAITING, Face.at("unrecognized", 101, 100, 12))
    }
}
