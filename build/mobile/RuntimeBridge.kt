package com.wails.app

import android.app.Application
import android.content.Context
import android.content.Intent
import io.github.ccch1mneyyy.dsh_app.phone.AppVisibility
import io.github.ccch1mneyyy.dsh_app.phone.ForegroundPhone
import io.github.ccch1mneyyy.dsh_app.runtime.*
import java.io.File
import java.io.FileNotFoundException
import java.util.TimeZone
import java.util.concurrent.Executors
import org.json.JSONObject

/** Activity recreation replaces neither the engine nor its application context. */
object RuntimeBridge : DshProcess.Listener {
    private lateinit var app: Context
    private lateinit var manifest: RuntimeManifest
    private lateinit var installer: RuntimeInstaller
    private val worker = Executors.newSingleThreadExecutor()
    private var service: EngineService? = null
    private var serviceID = 0
    private var process: DshProcess? = null
    private var phase = "checking"
    private var error = ""
    private var progress = 0
    private var current = false
    private var canDirect = false
    private var canSafe = false
    private var requested = ""
    @Volatile private var phone: ForegroundPhone? = null
    private var token = ""

    @JvmStatic private external fun bind()

    @JvmStatic @Synchronized fun bindApplication(context: Context) {
        if (::app.isInitialized) return
        app = context
        runCatching { AppVisibility.bind(context as Application) { phone?.stop() } }
        bind()
        worker.execute {
            try {
                manifest = RuntimeManifest.load(app)
                installer = RuntimeInstaller(app, manifest, {})
                installer.cleanupCommittedUpgrade()
                probe()
            } catch (_: FileNotFoundException) {
                finish("mobile/missing-asset")
            } catch (_: Exception) {
                finish("mobile/invalid-runtime")
            }
        }
    }

    private fun probe() {
        val installed = installer.isCurrent()
        val direct = installed && DirectLaunch.unavailable(installer.rootfs, manifest.abi) == null
        synchronized(this) {
            current = installed
            canDirect = direct
            canSafe = installed && SafeLaunch.supported(manifest.launchArgv)
            finish()
        }
    }

    @JvmStatic @Synchronized fun command(action: String): String {
        when (action) {
            "start", "direct", "safe", "install" -> {
                val install = action == "install"
                if (phase == "idle" && action == "safe" && !canSafe) {
                    error = SafeLaunch.UNAVAILABLE
                } else if (phase == "idle" && install != current && (action != "direct" || canDirect)) {
                    phase = if (install) "installing" else "starting"
                    error = ""
                    progress = 0
                    requested = action
                    try {
                        app.startForegroundService(Intent(app, EngineService::class.java).setAction(action))
                    } catch (_: Exception) {
                        finish("mobile/service")
                    }
                }
            }
            "stop" -> requestStop()
            "phone-enable" -> if (phase == "ready" && process?.phoneMounted == true) phone?.enable()
            "phone-stop" -> phone?.stop()
        }
        val status = JSONObject()
            .put("phase", phase).put("error", error)
            .put("phone", if (phase == "ready" && process?.phoneMounted == true) phone?.state() ?: "unavailable" else "unavailable")
            .put("current", current).put("direct", canDirect)
            .put("safeAvailable", canSafe).put("safe", requested == "safe")
            .put("progress", progress).put("method", process?.executionMode.orEmpty())
        if (::manifest.isInitialized) {
            status.put("dsh", manifest.dshVersion).put("node", manifest.nodeVersion)
        }
        if (action == "credentials" && phase == "ready") {
            status.put("port", process!!.port).put("token", token)
        }
        return status.toString()
    }

    @Synchronized fun begin(owner: EngineService, id: Int) {
        service = owner
        serviceID = id
        when (phase) {
            "installing" -> worker.execute {
                try {
                    installer.install { done, total ->
                        if (total > 0) synchronized(this) { progress = (100L * done / total).toInt() }
                    }
                    probe()
                } catch (_: Exception) {
                    finish("mobile/install")
                }
            }
            "starting" -> {
                val source = DshProcess(app, manifest, installer.rootfs, this)
                process = source
                val launch = requested
                worker.execute { start(source, launch) }
            }
            else -> finish()
        }
    }

    private fun start(source: DshProcess, launch: String) {
        try {
            val root = installer.rootfs
            val env = mapOf("TZ" to TimeZone.getDefault().id)
            if (launch == "safe") {
                val failure = SafeLaunch.prepare(root, File(app.filesDir, "runtime/lkg/lkg.json"))
                synchronized(this) {
                    if (source !== process) return
                    // No process was spawned. A queued stop wins over preflight.
                    if (phase != "starting" || failure != null) {
                        finish(if (phase == "stopping") "" else failure.orEmpty())
                        return
                    }
                }
                GuestSetup.writeResolvConf(app, root)
                source.start(env + SafeMode.GUEST_ENV, safe = true)
                return
            }
            GuestSetup.writeResolvConf(app, root)
            ProfilePatchMigration.migrate(root)
            phone = ForegroundPhone.prepare(app, root)
            source.start(env, phone = phone != null, directEngine = launch == "direct", searchOverlay = SessionSearchGuest.writeFiles(root)) {
                GuestSetup.writeAgentsMd(root, phoneStorage = false, visualReplies = false, directEngine = it)
            }
        } catch (_: Exception) {
            source.failStart("mobile/start")
            source.awaitExit()
            synchronized(this) {
                if (source === process) finish("mobile/start")
            }
        }
    }

    @Synchronized fun destroyed(owner: EngineService) {
        if (owner === service) requestStop()
    }

    private fun requestStop() {
        if (phase != "starting" && phase != "ready") return
        phase = "stopping"
        phone?.stop()
        token = ""
        process?.let { source -> worker.execute { source.stop() } }
    }

    @Synchronized private fun finish(failure: String = "") {
        phone?.close()
        phone = null
        token = ""
        process = null
        requested = ""
        phase = if (::installer.isInitialized) "idle" else "missing"
        error = failure
        service?.stopSelfResult(serviceID)
        service = null
    }

    // DSH stdout contains the single-use launch URL. Never forward raw lines to logcat or JS.
    override fun onLog(line: String, stream: String, storageLine: String) {}

    @Synchronized override fun onReady(source: DshProcess, baseUrl: String, token: String) {
        if (source !== process || phase != "starting") return
        this.token = token
        phase = "ready"
    }

    override fun onStartupFailure(source: DshProcess) {
        // DshProcess retains ownership until the waiter has reaped its children.
        worker.execute {
            synchronized(this) {
                if (source === process) {
                    token = ""
                    phase = "stopping"
                }
            }
        }
    }

    @Synchronized override fun onExit(source: DshProcess, code: Int, expected: Boolean) {
        if (source !== process) return
        finish(when {
            expected -> ""
            source.startupTokenTimedOut -> "mobile/timeout"
            source.startupError != null -> "mobile/start"
            else -> "mobile/exited"
        })
    }
}
