package com.wails.app

import io.github.ccch1mneyyy.dsh_app.runtime.DshProcess
import io.github.ccch1mneyyy.dsh_app.runtime.LastKnownGood
import io.github.ccch1mneyyy.dsh_app.runtime.SafeMode
import io.github.ccch1mneyyy.dsh_app.runtime.SafePolicy
import java.io.File
import java.nio.file.Files
import java.nio.file.LinkOption.NOFOLLOW_LINKS

internal object SafeLaunch {
    const val UNAVAILABLE = "mobile/safe-unavailable"
    const val PREFLIGHT = "mobile/safe-preflight"

    fun supported(argv: List<String>): Boolean {
        // PRoot's env -i drops process variables. The rescue home must override
        // the template's DSH_HOME in the guest, before the shell takes over.
        val env = argv.indexOf(DshProcess.GUEST_ENV)
        val shell = argv.indexOf("/bin/sh")
        if (argv.indexOf("/usr/bin/env") !in 0 until env || shell <= env) return false
        return argv.subList(env + 1, shell).none { it.substringBefore('=') in SafeMode.GUEST_ENV } &&
            argv.drop(shell + 1).count { SafeMode.profileArg(it, safe = true) != null } == 1
    }

    // Validate every existing ancestor. The profile initializer renames and
    // removes its previous target, and prepare() can replace directory aliases.
    private fun safeDirectory(root: File, dir: File): Boolean {
        var path = root.toPath()
        for (part in path.relativize(dir.toPath())) {
            path = path.resolve(part)
            if (Files.notExists(path, NOFOLLOW_LINKS)) return true
            if (!Files.isDirectory(path, NOFOLLOW_LINKS)) return false
        }
        return true
    }

    private fun activeEnv(file: File): Boolean = file.exists() && file.useLines { lines ->
        lines.any { '=' in it && !it.trimStart().startsWith('#') }
    }

    /** No overrides, moves or repairs are authorized by a manual safe start. */
    fun prepare(root: File, lastGood: File): String? {
        try {
            val rescue = SafeMode.guestFile(root, SafeMode.GUEST_DIR)
            val home = SafeMode.guestFile(root, SafeMode.HOME)
            val profile = File(home, "profiles/${SafeMode.PROFILE}")
            if (!Files.isDirectory(root.toPath(), NOFOLLOW_LINKS) ||
                !safeDirectory(root, profile) || !safeDirectory(root, File(rescue, "agents")) ||
                !safeDirectory(root, File(rescue, "bin"))
            ) return UNAVAILABLE

            val cwd = File(root, "root")
            val patch = File(home, "cordis.patch.yml")
            val env = File(home, ".env")
            val checked = SafeMode.MOVABLE.map { SafeMode.guestFile(root, it) } + listOf(patch, env)
            if (Files.isSymbolicLink(cwd.toPath()) || Files.isSymbolicLink(File(cwd, ".dsh").toPath()) ||
                checked.any { Files.isSymbolicLink(it.toPath()) || (it.exists() && (!it.isFile || !it.canRead())) }
            ) return PREFLIGHT

            // DSH also imports non-bootstrap variables from the launch cwd.
            // The rescue home persists across runs and has its own global layer.
            if (SafeMode.preflight(root).isNotEmpty() || activeEnv(File(cwd, ".env")) || activeEnv(env) ||
                (patch.exists() && !SafeMode.isTrivialPatch(patch.readText()))
            ) return PREFLIGHT

            val lkg = LastKnownGood.load(lastGood)
            SafeMode.prepare(root, SafeMode.Briefing(
                failure = null, reason = SafePolicy.REASON_MANUAL, moved = emptyList(),
                lkgAt = lkg?.at, lkgBundles = lkg?.snapshot?.bundles.orEmpty(),
                lkgVersions = lkg?.snapshot?.versions.orEmpty(), failureLog = emptyList(),
            ))
            return null
        } catch (_: Exception) {
            return UNAVAILABLE
        }
    }
}
