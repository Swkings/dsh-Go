package com.wails.app

import io.github.ccch1mneyyy.dsh_app.runtime.DshProcess
import io.github.ccch1mneyyy.dsh_app.runtime.LastKnownGood
import io.github.ccch1mneyyy.dsh_app.runtime.ProfileSnapshot
import io.github.ccch1mneyyy.dsh_app.runtime.SafeMode
import java.io.File
import java.nio.file.Files
import org.junit.After
import org.junit.Assert.*
import org.junit.Test

class SafeLaunchTest {
    private val base = Files.createTempDirectory("engine-safe").toFile()
    private val root = File(base, "rootfs").apply { mkdir() }
    private val lastGood = File(base, "lkg/lkg.json")
    private fun file(path: String): File = SafeMode.guestFile(root, path)
    private fun write(path: String, text: String): File = file(path).apply {
        parentFile!!.mkdirs()
        writeText(text)
    }

    @After fun cleanUp() { base.deleteRecursively() }

    @Test fun requiresBothGuestOverridesAndASingleSafeProfileSelection() {
        val env = listOf("/usr/bin/env", "-i", "DSH_HOME=/root/.dsh", DshProcess.GUEST_ENV)
        val command = "echo $$ > /tmp/dsh-web.pid; exec /usr/local/bin/dsh web --patch /opt/overlay.patch.yml"
        val argv = env + listOf("/bin/sh", "-c", command)
        assertTrue(SafeLaunch.supported(argv))
        assertTrue(SafeLaunch.supported(argv.dropLast(1) + command.replace(" web ", " ${SafeMode.PROFILE_ARGS_PLACEHOLDER} ")))
        assertFalse(SafeLaunch.supported(argv - DshProcess.GUEST_ENV))
        assertFalse(SafeLaunch.supported(argv - command))
        assertFalse(SafeLaunch.supported(argv + command))
        assertFalse(SafeLaunch.supported(env + listOf("DSH_HOME=/root/.dsh", "/bin/sh", "-c", command)))
        assertFalse(SafeLaunch.supported((argv - DshProcess.GUEST_ENV) + DshProcess.GUEST_ENV))
    }

    @Test fun userProfileAndPluginSettingsStaySeparateAcrossRepeatedStarts() {
        val normal = write("/root/.dsh/profiles/web/cordis.patch.yml", "private application preferences")
        val agents = write("/root/.dsh/AGENTS.md", "original instructions")
        val ordinary = write("/root/.dsh/.env", "HTTP_PROXY=http://proxy.invalid\n")
        write("/root/.env", "# optional = not set\n")
        write("/root/.dsh/cordis.patch.yml", "# optional\n[]\n")
        write("/root/project/.env", "unused=project\n")
        val saved = write("${SafeMode.HOME}/sessions/rescue.jsonl", "previous rescue")
        val good = ProfileSnapshot(listOf("test-bundle"), emptySet(), mapOf("test-bundle" to "1.0.0"), "private settings")
        LastKnownGood.save(lastGood, good, 123L)
        repeat(2) {
            assertNull(SafeLaunch.prepare(root, lastGood))
            assertEquals(SafeMode.OVERLAY_YAML, file(SafeMode.OVERLAY).readText())
            val briefing = file("${SafeMode.AGENTS_HOME}/AGENTS.md").readText()
            assertTrue(briefing.contains(SafeMode.PROFILE))
            assertTrue(briefing.contains("`test-bundle`@1.0.0"))
            assertFalse(briefing.contains("private"))
            assertFalse(file("${SafeMode.GUEST_DIR}/lkg.json").readText().contains("private"))
            assertEquals("previous rescue", saved.readText())
            assertEquals("original instructions", agents.readText())
            assertEquals("private application preferences", normal.readText())
            assertEquals("HTTP_PROXY=http://proxy.invalid\n", ordinary.readText())
            assertEquals(good, LastKnownGood.load(lastGood)?.snapshot)
        }
    }

    @Test fun activeOverridesBlockWithoutMovingFilesOrWritingRescueData() {
        for ((path, text) in listOf(
            "/root/.dsh/cordis.patch.yml" to "- id: custom",
            "/root/.dsh/.env" to "NODE_OPTIONS=fixture",
            "/root/.env" to "PATH=fixture",
            "/root/.env" to "EXAMPLE=value",
            "${SafeMode.HOME}/.env" to "EXAMPLE=value",
            "${SafeMode.HOME}/cordis.patch.yml" to "- id: custom",
        )) {
            val target = write(path, text)
            assertEquals(SafeLaunch.PREFLIGHT, SafeLaunch.prepare(root, lastGood))
            assertEquals(text, target.readText())
            assertFalse(file(SafeMode.OVERLAY).exists())
            target.writeText("")
        }
        assertNull(SafeLaunch.prepare(root, lastGood))
    }

    @Test fun aliasesInTheRescuePathAreNeverUsedOrReplaced() {
        val original = file("/root/.dsh").apply { mkdirs() }
        val sentinel = write("/root/.dsh/keep", "normal")
        for (path in listOf("/var/lib/dsh-app", SafeMode.HOME, "${SafeMode.HOME}/profiles",
            "${SafeMode.HOME}/profiles/${SafeMode.PROFILE}")) {
            val link = file(path).apply { parentFile!!.mkdirs() }
            Files.createSymbolicLink(link.toPath(), original.toPath())
            try {
                assertEquals(SafeLaunch.UNAVAILABLE, SafeLaunch.prepare(root, lastGood))
                assertTrue(Files.isSymbolicLink(link.toPath()))
                assertEquals(listOf("keep"), original.list()!!.toList())
                assertEquals("normal", sentinel.readText())
                assertFalse(file(SafeMode.OVERLAY).exists())
            } finally {
                Files.delete(link.toPath())
            }
        }
        val file = write("${SafeMode.HOME}/profiles/${SafeMode.PROFILE}", "keep")
        assertEquals(SafeLaunch.UNAVAILABLE, SafeLaunch.prepare(root, lastGood))
        assertEquals("keep", file.readText())
    }

    @Test fun aDamagedNormalHomeDoesNotRequireAnInPlaceRepair() {
        val original = write("/root/.dsh", "not a directory")
        assertNull(SafeLaunch.prepare(root, lastGood))
        assertEquals("not a directory", original.readText())
        assertTrue(file(SafeMode.HOME).isDirectory)
    }
}
