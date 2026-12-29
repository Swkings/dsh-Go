package io.github.ccch1mneyyy.dsh_app.phone

import java.time.ZoneId

/** No operation carries a caller-supplied URI, component, flags or action. */
internal class DraftDestination private constructor(val action: String, val uri: String) {
    companion object {
        fun from(spec: IntentSpec): DraftDestination? = when (spec) {
            is IntentSpec.Dial -> IntentSpec.phoneNumber(spec.number)?.let {
                DraftDestination(android.content.Intent.ACTION_DIAL, "tel:$it")
            }
            is IntentSpec.SmsDraft -> if (spec.number == null)
                DraftDestination(android.content.Intent.ACTION_SENDTO, "smsto:") else null
            is IntentSpec.Calendar -> DraftDestination(android.content.Intent.ACTION_INSERT, "content://com.android.calendar/events")
            // Only the generic text query, never a vendor route or a caller-supplied URI.
            is IntentSpec.Navigate -> if (spec.destination != null && spec.lat == null && spec.lng == null && spec.map == null)
                DraftDestination(android.content.Intent.ACTION_VIEW, NavUris.geo(spec)) else null
            else -> null
        }
    }
}

/** The platform can resolve and open one reviewed system intent. No generic URI or command entry. */
internal interface ForegroundSurface {
    val packageName: String
    val enableText: String
    fun unlocked(): Boolean
    fun show(ticket: PromptTicket)
    fun resolve(spec: IntentSpec): DraftPlan?
    fun describe(plan: DraftPlan, caller: PhoneCaller): String
    fun open(plan: DraftPlan, commit: () -> Boolean): SysResult
}

internal data class DraftPlan(
    val spec: IntentSpec,
    override val target: SystemTarget.Known,
    val component: String,
) : SystemLaunch {
    override val packageName: String get() = target.app.packageName

    companion object {
        fun forHandler(spec: IntentSpec, handler: SystemHandler, defaultSms: () -> String?): DraftPlan? {
            // A handler for smsto: is not necessarily the user's default SMS app.
            if (spec is IntentSpec.SmsDraft && handler.packageName != defaultSms()) return null
            val target = AppEntry(handler.packageName, PhoneAppIdentity(handler.packageName, handler.uid))
            return DraftPlan(spec, SystemTarget.Known(target), handler.component)
        }
    }

    fun receipt(started: Boolean): SysResult {
        val message = when {
            spec is IntentSpec.Navigate && started -> "Requested map search only. No route or result confirmed. Do not retry."
            spec is IntentSpec.Navigate -> "Opening the map search is unconfirmed. Check the phone and do not retry."
            spec is IntentSpec.SmsDraft && started -> "Requested SMS editor only. The user must choose a recipient and send. Do not retry."
            spec is IntentSpec.SmsDraft -> "Opening the SMS editor is unconfirmed. Check the default SMS app and do not retry."
            started -> "Requested editor only. The user must finish in Android. Do not retry."
            else -> "Opening the editor is unconfirmed. Check the phone and do not retry."
        }
        return SysResult(started, message, target)
    }
}

private val dialFields = setOf("kind", "number")
private val calendarFields = setOf("kind", "title", "begin", "end", "all_day", "location", "description")
private val smsFields = setOf("kind", "text")
private val mapFields = setOf("kind", "destination")
private val restrictedIntent = PhoneToolCatalog.Tool(
    PhoneToolCatalog.INTENT,
    "Request the foreground Android dial pad (number), calendar event editor " +
        "(title, begin, optional end, all_day, location and description), " +
        "sms_draft (text only, no recipient, default SMS app only), or navigate (destination, map search only, no route). " +
        "Local native confirmation required. Never places a call, saves an event or sends a message. Do not retry.",
    mapOf(
        "kind" to mapOf("type" to "string", "enum" to listOf("dial", "calendar", "navigate", "sms_draft")),
        "destination" to mapOf("type" to "string", "description" to "Place name or address for map search"),
        "number" to mapOf("type" to "string", "description" to "Dial pad only"),
        "text" to mapOf("type" to "string", "description" to "SMS draft body, one line up to 256 characters"),
        "title" to mapOf("type" to "string"),
        "begin" to mapOf("type" to "string", "description" to "Local YYYY-MM-DDThh:mm or YYYY-MM-DD"),
        "end" to mapOf("type" to "string", "description" to "Local YYYY-MM-DDThh:mm or YYYY-MM-DD"),
        "all_day" to mapOf("type" to "boolean", "description" to "Defaults to true for a date-only begin"),
        "location" to mapOf("type" to "string", "description" to "Calendar event location"),
        "description" to mapOf("type" to "string", "description" to "Calendar event notes"),
    ), listOf("kind"),
).toJson()

private fun refused() = ToolOutput("Foreground draft unavailable or declined. Do not retry automatically.", true)

// Single-line, fully displayed draft fields. UI control and direction overrides can obscure the actual target.
private val control = Regex("[\\p{Cc}\\p{Cf}\\p{Zl}\\p{Zp}]")
private fun validFields(args: Map<String, Any?>): Boolean {
    val allowed = when (args["kind"]) {
        "dial" -> dialFields
        "sms_draft" -> smsFields
        "calendar" -> calendarFields
        "navigate" -> mapFields
        else -> return false
    }
    return args.all { (key, value) ->
        when {
            key !in allowed -> false
            key == "all_day" -> value is Boolean
            else -> value is String && value.isNotBlank() && value.length <= 256 && !control.containsMatchIn(value)
        }
    }
}

/** One foreground admission per native opt-in. Neither the host nor the WebView can answer the dialog. */
internal class ForegroundCore(
    private val surface: ForegroundSurface,
    private val clock: () -> Long,
    private val changed: () -> Unit,
) {
    private val prompts = PromptArbiter(clock)
    private val tasks = PhoneTasks(clock)
    private val worker = SerialWorker("dsh-foreground")
    private val retired = mutableSetOf<Pair<String, String>>()
    @Volatile private var optIn: PromptTicket? = null
    @Volatile private var readyUntil = 0L
    @Volatile private var active: Invocation? = null

    val server = McpServer(listOf(restrictedIntent), { _, _, _ -> refused() }, unavailableTool = { name ->
        if (name == PhoneToolCatalog.INTENT && enabled()) null else refused()
    })

    private fun enabled() = clock() < readyUntil && surface.unlocked()

    @Synchronized fun state(): String = when {
        optIn != null -> "confirming"
        active != null -> "pending"
        tasks.isStopped() || retired.size >= MAX_RUNS -> "unavailable"
        enabled() -> "ready"
        else -> "off"
    }

    @Synchronized fun enable() {
        if (state() != "off" || !surface.unlocked()) return
        val request = ConfirmRequest(surface.enableText, null, null, false, allowRound = false)
        val ticket = prompts.begin(null, this, PromptContent(PromptKind.NATIVE_CONFIRM, request.sentence, request),
            30_000, surface::unlocked) ?: return
        optIn = ticket
        ticket.onFinished {
            synchronized(this) {
                if (ticket === optIn) {
                    optIn = null
                    if (ticket.finalResult().outcome == PromptOutcome.ALLOW_ONCE) {
                        readyUntil = clock() + tasks.idleMs
                        changed()
                    }
                }
            }
        }
        surface.show(ticket)
    }

    @Synchronized fun stop() {
        val pending = active
        active = null
        val wasEnabled = readyUntil != 0L
        readyUntil = 0L
        optIn = null
        if (pending != null) {
            tasks.stop("Foreground access revoked", PhoneTasks.StopSource.ENVIRONMENT)
            worker.interruptCurrent(tasks)
        }
        prompts.stopAll()
        if (wasEnabled) changed()
    }

    fun close() { stop(); worker.shutdown() }

    @Synchronized fun disconnected(connection: Any) {
        if (active?.connection === connection) stop()
    }

    @Synchronized fun end(end: McpServer.Dispatch.RunEnd): PhoneBridge.EndWork {
        val key = end.sessionId to end.runId
        if (retired.size < MAX_RUNS) retired += key
        if (active?.key == key) stop()
        return PhoneBridge.EndWork(end.ack()) {}
    }

    // Called under the launch socket lock, before scheduling. A queued call cannot adopt
    // later opt-ins, another conversation, or a new engine's resources.
    @Synchronized fun admit(call: McpServer.Dispatch.Call, connection: Any): PhoneCallWork {
        fun deny() = PhoneCallWork({ McpServer.result(call.id, McpServer.toolResult(refused())) })
        val caller = call.caller ?: return deny()
        if (caller.runLifecycle != 1 || call.name != PhoneToolCatalog.INTENT || !validFields(call.args) ||
            control.containsMatchIn(caller.sessionId) || !enabled() || active != null ||
            retired.size >= MAX_RUNS || !retired.add(caller.sessionId to caller.runId)) return deny()
        val owner = (tasks.begin() as? PhoneTasks.Begin.Go)?.owner ?: return deny()
        val invocation = Invocation(connection, caller, owner)
        tasks.callStarted()
        active = invocation
        return PhoneCallWork({
            try {
                call.run { _, input, _ -> invocation.run(input) }
            } finally {
                synchronized(this) {
                    tasks.callEnded(owner)
                    if (active === invocation) {
                        active = null
                        readyUntil = 0L
                        tasks.finish(owner.taskId)
                        changed()
                    }
                }
            }
        })
    }

    /** Exactly one owner, caller, deadline, resolved package/UID and draft span the wait and dispatch. */
    private inner class Invocation(
        val connection: Any,
        val caller: PhoneCaller,
        val owner: PhoneTasks.Owner,
    ) : PhoneEnv, UserGate, SystemApi {
        val key = caller.sessionId to caller.runId
        private val deadline = minOf(readyUntil, clock() + 120_000)
        private val zone = ZoneId.systemDefault()
        private var approved: DraftPlan? = null
        private val policies = PhonePolicies(autoDismissEnabled = false)
        override val installedPackage get() = surface.packageName

        override fun enabled() = active === this && clock() < deadline && surface.unlocked() && tasks.isCurrent(owner)
        override fun isLocked() = !surface.unlocked()
        override fun gate() = this
        override fun policies() = policies
        override fun driver(screen: PhoneScreen): PhoneDriver? = null
        override fun a11yState() = A11yState.DISABLED
        override fun backgroundUnavailable() = UNAVAILABLE
        override fun notifyFix(kind: String) {}
        override fun zone() = zone
        override fun system() = this
        override fun handoff(reason: String, timeoutMs: Long) = HandoffResult.UNAVAILABLE
        override fun status(text: String?) {}
        override fun apps() = emptyList<AppEntry>()
        override fun isInstalled(pkg: String) = false
        override fun prepareLaunch(app: AppEntry) = Either.Left(UNAVAILABLE)
        override fun prepareUrl(url: String) = Either.Left(UNAVAILABLE)
        override fun notify(title: String, text: String) = SysResult(false, UNAVAILABLE)
        override fun clipboardGet() = SysResult(false, UNAVAILABLE)
        override fun clipboardSet(text: String) = SysResult(false, UNAVAILABLE)

        override fun prepareIntent(spec: IntentSpec, selectedApp: AppEntry?): Either<String, SystemLaunch> {
            if (!enabled() || selectedApp != null || DraftDestination.from(spec) == null)
                return Either.Left(UNAVAILABLE)
            val plan = surface.resolve(spec)
            if (plan == null || plan.packageName in SafetyRules.SYSTEM_PACKAGES)
                return Either.Left(if (spec is IntentSpec.SmsDraft) SMS_UNAVAILABLE else UNAVAILABLE)
            return Either.Right(plan)
        }

        override fun confirm(request: ConfirmRequest): Decision {
            if (request.owner !== owner || request.allowRound || !enabled()) return Decision.DENY
            val content = PromptContent(PromptKind.NATIVE_CONFIRM, request.sentence, request, caller.sessionId)
            val ticket = prompts.begin(null, this, content, minOf(request.timeoutMs, deadline - clock()), ::enabled)
                ?: return Decision.UNAVAILABLE
            surface.show(ticket)
            return when (ticket.await().outcome) {
                PromptOutcome.ALLOW_ONCE -> Decision.ALLOW_ONCE
                PromptOutcome.TIMEOUT -> Decision.TIMEOUT
                PromptOutcome.STOPPED -> Decision.STOP
                else -> Decision.DENY
            }
        }

        fun run(input: Map<String, Any?>): ToolOutput {
            if (!enabled()) return refused()
            val core = PhoneCore(this, tasks, ActionLog(), worker)
            val prepared = when (val result = core.prepareCall(PhoneToolCatalog.INTENT, input, owner)) {
                is Either.Left -> return result.value
                is Either.Right -> result.value
            }
            val plan = prepared.launch as? DraftPlan ?: return refused()
            if (!enabled() || core.safety.checkOpen(plan.packageName, null) != null) return refused()
            val verdict = core.safety.confirmationOnce(surface.describe(plan, caller), plan.packageName, null, "draft")
            if (core.safety.resolve(verdict, SerialWorker.Scope(), owner) !is SafetyGate.Result.Go || !enabled())
                return refused()
            approved = plan
            // Core re-resolves the handler after waiting. A changed plan fails, never re-prompts.
            return core.call(prepared, worker, remainingMs = { deadline - clock() })
        }

        override fun launch(plan: SystemLaunch, dispatch: PhoneTasks.SystemDispatch): SysResult {
            if (plan !is DraftPlan || !enabled()) return SysResult(false, UNAVAILABLE)
            if (plan != approved) return SysResult(false, if (plan.spec is IntentSpec.SmsDraft) SMS_UNAVAILABLE else UNAVAILABLE)
            return surface.open(plan) { enabled() && dispatch.commitStart() }
        }
    }

    companion object {
        private const val SMS_UNAVAILABLE = "Cannot verify the default Android SMS app. No draft opened. Do not retry."
        private const val UNAVAILABLE = "No eligible foreground handler. No automatic retries."
        private const val MAX_RUNS = 256 // same bounded run history as PhoneTaskSessions
    }
}
