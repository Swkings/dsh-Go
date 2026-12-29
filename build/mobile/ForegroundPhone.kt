package io.github.ccch1mneyyy.dsh_app.phone

import android.app.Activity
import android.app.Application
import android.app.KeyguardManager
import android.content.BroadcastReceiver
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.content.pm.ActivityInfo
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.os.PowerManager
import android.os.SystemClock
import android.provider.CalendarContract
import android.provider.Telephony
import com.wails.app.MainActivity
import com.wails.app.R
import java.io.File
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter

/** A notification, a foreground service and a resumed WebView are distinct Android states. */
internal object AppVisibility : Application.ActivityLifecycleCallbacks {
    @Volatile var current: MainActivity? = null
        private set
    private lateinit var revoke: () -> Unit
    var registered = false
        private set

    fun bind(app: Application, onLeave: () -> Unit) {
        revoke = onLeave
        val receiver = object : BroadcastReceiver() {
            override fun onReceive(context: Context, intent: Intent) {
                if (intent.action == Intent.ACTION_SCREEN_OFF) revoke()
            }
        }
        val filter = IntentFilter(Intent.ACTION_SCREEN_OFF)
        if (Build.VERSION.SDK_INT >= 33) app.registerReceiver(receiver, filter, Context.RECEIVER_NOT_EXPORTED)
        else app.registerReceiver(receiver, filter)
        app.registerActivityLifecycleCallbacks(this)
        registered = true
    }

    fun isResumed(activity: Activity) = activity === current && !activity.isFinishing && !activity.isDestroyed
    override fun onActivityResumed(activity: Activity) {
        if (activity !is MainActivity) return
        if (current != null && current !== activity) revoke()
        current = activity
    }
    override fun onActivityPaused(activity: Activity) {
        if (current === activity) {
            current = null
            revoke()
        }
    }
    override fun onActivityDestroyed(activity: Activity) = onActivityPaused(activity)
    override fun onActivityStopped(activity: Activity) = onActivityPaused(activity)
    override fun onActivityCreated(activity: Activity, savedInstanceState: Bundle?) {}
    override fun onActivityStarted(activity: Activity) {}
    override fun onActivitySaveInstanceState(activity: Activity, outState: Bundle) {}
}

internal class ForegroundPhone private constructor(private val app: Context, private val root: File) : ForegroundSurface {
    private val main = Handler(Looper.getMainLooper())
    private val power = app.getSystemService(PowerManager::class.java)
    private val keyguard = app.getSystemService(KeyguardManager::class.java)
    private val pm = app.packageManager
    private val core = ForegroundCore(this, SystemClock::elapsedRealtime, ::catalogChanged)
    private val bridge = PhoneBridge(core.server, {}, core::admit, ::disconnected, core::end)

    companion object {
        fun prepare(app: Context, root: File): ForegroundPhone? {
            PhoneGuest.clearConfig(root)
            if (!AppVisibility.registered) return null
            val phone = ForegroundPhone(app, root)
            return try {
                PhoneGuest.writeFiles(root, "")
                PhoneGuest.writeConfig(root, phone.bridge.start(withTcp = false))
                phone
            } catch (_: Exception) {
                phone.close()
                null
            }
        }
    }

    private fun catalogChanged() { main.post { if (bridge.listening) bridge.toolsChanged() } }
    private fun disconnected(connection: Any) {
        if (bridge.connected) core.disconnected(connection) else core.stop()
    }
    fun state() = if (bridge.connected) core.state() else "unavailable"
    fun enable() { if (bridge.connected) core.enable() }
    fun stop() = core.stop()
    fun close() {
        core.close()
        bridge.stop()
        PhoneGuest.clearConfig(root)
    }

    override val packageName get() = app.packageName
    override val enableText get() = app.getString(R.string.foreground_enable)
    override fun unlocked(): Boolean = runCatching {
        val activity = AppVisibility.current ?: return false
        AppVisibility.isResumed(activity) && power.isInteractive && !keyguard.isDeviceLocked && !keyguard.isKeyguardLocked
    }.getOrDefault(false)

    override fun show(ticket: PromptTicket) {
        main.post {
            if (!ticket.live) return@post
            val host = AppVisibility.current
            val presentation = ticket.attempt(PromptSurface.APP)
            val dismiss = if (host != null && presentation != null && unlocked())
                PhonePromptUi.showDialog(host, presentation) else null
            if (dismiss == null) {
                ticket.unavailable()
                return@post
            }
            val tick = object : Runnable {
                override fun run() {
                    if (ticket.live) main.postDelayed(this, minOf(250L, ticket.remainingMs).coerceAtLeast(1))
                }
            }
            ticket.onFinished { main.post { main.removeCallbacks(tick); dismiss() } }
            tick.run()
        }
    }

    private fun intent(spec: IntentSpec): Intent? {
        val destination = DraftDestination.from(spec) ?: return null
        val draft = Intent(destination.action, Uri.parse(destination.uri))
        if (spec is IntentSpec.SmsDraft) draft.putExtra("sms_body", spec.text)
        if (spec is IntentSpec.Calendar) {
            draft.putExtra(CalendarContract.Events.TITLE, spec.title)
                .putExtra(CalendarContract.EXTRA_EVENT_BEGIN_TIME, spec.beginMs)
                .putExtra(CalendarContract.EXTRA_EVENT_END_TIME, spec.endMs)
                .putExtra(CalendarContract.EXTRA_EVENT_ALL_DAY, spec.allDay)
            spec.location?.let { draft.putExtra(CalendarContract.Events.EVENT_LOCATION, it) }
            spec.description?.let { draft.putExtra(CalendarContract.Events.DESCRIPTION, it) }
        }
        return draft
    }

    private fun handler(info: ActivityInfo?): SystemHandler? {
        if (info == null || !info.exported) return null
        val application = info.applicationInfo ?: return null
        if (!application.enabled || application.packageName != info.packageName) return null
        if (!SystemHandlers.componentEnabled(info.enabled) {
            pm.getComponentEnabledSetting(ComponentName(info.packageName, info.name))
        }) return null
        return SystemHandler(info.packageName, info.name, application.uid)
    }

    // Accept only a known default handler, then pin the same component and UID after consent.
    override fun resolve(spec: IntentSpec): DraftPlan? = runCatching {
        val draft = intent(spec) ?: return null
        val flags = PackageManager.MATCH_DEFAULT_ONLY
        val matches = pm.queryIntentActivities(draft, flags).map { handler(it.activityInfo) ?: return null }
        val selected = handler(pm.resolveActivity(draft, flags)?.activityInfo)
        val known = SystemHandlers.resolve(matches, selected, null, false) as? SystemResolution.Known ?: return null
        DraftPlan.forHandler(spec, known.handler) { Telephony.Sms.getDefaultSmsPackage(app) }
    }.getOrNull()

    override fun describe(plan: DraftPlan, caller: PhoneCaller): String {
        val description = when (val spec = plan.spec) {
            is IntentSpec.Dial -> app.getString(R.string.foreground_dial, spec.number)
            is IntentSpec.SmsDraft -> app.getString(R.string.foreground_sms, spec.text)
            is IntentSpec.Navigate -> app.getString(R.string.foreground_map, spec.destination)
            is IntentSpec.Calendar -> {
                val fmt = DateTimeFormatter.ISO_OFFSET_DATE_TIME.withZone(ZoneId.systemDefault())
                val details = listOfNotNull(
                    app.getString(if (spec.allDay) R.string.foreground_daily else R.string.foreground_timed),
                    spec.location?.let { app.getString(R.string.foreground_location, it) },
                    spec.description?.let { app.getString(R.string.foreground_description, it) },
                ).joinToString("\n")
                app.getString(R.string.foreground_calendar, spec.title, fmt.format(Instant.ofEpochMilli(spec.beginMs)),
                    fmt.format(Instant.ofEpochMilli(spec.endMs)), details)
            }
            else -> error("Unsupported draft")
        }
        return app.getString(R.string.foreground_target, caller.sessionId, plan.packageName, description)
    }

    override fun open(plan: DraftPlan, commit: () -> Boolean): SysResult {
        val expires = SystemClock.elapsedRealtime() + 3000
        val request = MainThreadCall {
            val host = AppVisibility.current
            val draft = intent(plan.spec)
            if (host == null || draft == null || !unlocked() || resolve(plan.spec) != plan) return@MainThreadCall false
            draft.component = ComponentName(plan.packageName, plan.component)
            if (SystemClock.elapsedRealtime() >= expires || !commit()) return@MainThreadCall false
            runCatching { host.startActivity(draft) }.isSuccess
        }
        main.post(request::run)
        return plan.receipt(request.await(3000) == true)
    }
}
