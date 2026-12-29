package io.github.ccch1mneyyy.dsh_app.phone

import org.junit.After
import org.junit.Assert.*
import org.junit.Test

internal class ForegroundCoreTest : ForegroundSurface {
    private var now = 1L
    private val controller = ForegroundCore(this, { now }) {}
    private val relay = Any()
    private var visible = true
    private var target = "example.dial"
    private var defaultSms: String? = null
    private var uid = 87
    private var startFails = false
    private var beforeCommit: () -> Unit = {}
    private var onDraft: (PromptPresentation) -> Unit = { it.choose(PromptChoice.ALLOW_ONCE) }
    private val shown = mutableListOf<PromptPresentation>()
    private val attempts = mutableListOf<IntentSpec>()
    override val packageName = "io.github.swkings.dshgo.engine"
    override val enableText = "Enable once"
    override fun unlocked() = visible
    override fun show(ticket: PromptTicket) {
        val p = ticket.attempt(PromptSurface.APP) ?: return
        shown.add(p)
        assertTrue(p.markShown())
        assertEquals(listOf(PromptChoice.ALLOW_ONCE, PromptChoice.REJECT), ticket.content.choices)
        if (ticket.content.sessionId != null) onDraft(p)
    }
    override fun resolve(spec: IntentSpec): DraftPlan? {
        if (target.isEmpty()) return null
        return DraftPlan.forHandler(spec, SystemHandler(target, "ExampleActivity", uid)) {
            assertTrue(spec is IntentSpec.SmsDraft)
            defaultSms
        }
    }
    override fun describe(plan: DraftPlan, caller: PhoneCaller) = "${caller.sessionId} / ${plan.packageName} / ${plan.spec}"
    override fun open(plan: DraftPlan, commit: () -> Boolean): SysResult {
        beforeCommit()
        val committed = commit()
        if (committed) attempts.add(plan.spec)
        assertFalse(commit())
        return plan.receipt(committed && !startFails)
    }

    private val dial = """{"kind":"dial","number":"+123456"}"""
    private val sms = """{"kind":"sms_draft","text":"Meet by 10? & #12"}"""
    private val mapSearch = """{"kind":"navigate","destination":"A & B+站/1?q=#x"}"""
    private val valid = """{"v":1,"sessionId":"origin","runId":"run","callId":"call","runLifecycle":1}"""
    private fun call(args: String = dial, caller: String = valid, name: String = "intent"): McpServer.Dispatch {
        val meta = if (caller.isEmpty()) "" else ""","_meta":{"dsh-go/phone-caller":$caller}"""
        return controller.server.dispatch("""{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"$name","arguments":$args$meta}}""")
    }
    private fun submit(args: String = dial, caller: String = valid): String {
        val call = call(args, caller)
        return if (call is McpServer.Dispatch.Call) controller.admit(call, relay).run()!! else (call as McpServer.Dispatch.Reply).line
    }
    private fun enable() {
        controller.enable()
        assertEquals("confirming", controller.state())
        assertTrue(shown.last().choose(PromptChoice.ALLOW_ONCE))
        assertEquals("ready", controller.state())
    }

    @After fun close() = controller.close()

    @Test fun androidDestinationsAreFixedSystemRequestsOnly() {
        val pad = DraftDestination.from(IntentSpec.Dial("+123 456"))!!
        assertEquals("android.intent.action.DIAL", pad.action)
        assertEquals("tel:+123456", pad.uri)
        assertNull(DraftDestination.from(IntentSpec.Dial("tel:+123456")))
        assertNull(DraftDestination.from(IntentSpec.Dial("*123#")))
        assertNull(DraftDestination.from(IntentSpec.Share("anything", null)))
        val editor = DraftDestination.from(IntentSpec.Calendar("Title", 0, 1, false, null, null))!!
        assertEquals("android.intent.action.INSERT", editor.action)
        assertEquals("content://com.android.calendar/events", editor.uri)
    }

    @Test fun gatesOptInAndEveryActivityLaunch() {
        assertTrue(call() is McpServer.Dispatch.Reply)
        visible = false
        controller.enable()
        assertEquals("off", controller.state())
        visible = true
        controller.enable()
        val stale = shown.last()
        controller.stop()
        assertFalse(stale.choose(PromptChoice.ALLOW_ONCE))
        controller.enable()
        now += 30_001
        shown.last().ticket.check()
        assertEquals("off", controller.state())
        enable()
        onDraft = { p ->
            assertEquals("pending", controller.state())
            assertEquals("origin", p.ticket.content.sessionId)
            assertTrue(p.ticket.content.text.contains("+123456"))
            assertFalse(p.choose(PromptChoice.ALLOW_APP))
            assertTrue(p.choose(PromptChoice.ALLOW_ONCE))
        }
        val result = submit()
        assertTrue(result, result.contains("Requested editor only"))
        assertEquals(listOf(IntentSpec.Dial("+123456")), attempts)
        assertEquals("off", controller.state())
        enable()
        submit()
        assertEquals(1, attempts.size)
    }

    @Test fun rejectsArbitraryUrisServiceCodesUnknownToolsAndUnattributedCalls() {
        enable()
        for (name in listOf("open", "screen", "android_shell", "task", "run", "clipboard", "diagnostics"))
            assertTrue(call(name = name) is McpServer.Dispatch.Reply)
        submit(caller = "")
        submit(caller = valid.replace("\"runLifecycle\":1", "\"runLifecycle\":0"))
        for (args in listOf(
            """{"kind":"share","text":"no"}""",
            """{"kind":"dial","number":"123","uri":"intent://anything"}""",
            """{"kind":"calendar","title":"ok","begin":"2027-02-02","component":"other"}""",
            """{"kind":"dial","number":"*123#"}""",
            """{"kind":"dial","number":"https://example.invalid"}""",
            """{"kind":"dial","number":"tel:123"}""",
        ).withIndex()) {
            if (controller.state() == "off") enable()
            submit(args.value, valid.replace("\"run\"", "\"run${args.index}\""))
        }
        assertTrue(shown.none { it.ticket.content.sessionId != null })
        assertTrue(attempts.isEmpty())
    }

    @Test fun createsCalendarDraftWithoutAppAccessOrArbitraryExtras() {
        enable()
        submit("""{"kind":"calendar","begin":"2027-02-03T18:00","title":"Team sync"}""")
        val spec = attempts.single() as IntentSpec.Calendar
        assertEquals("Team sync", spec.title)
        assertEquals(3_600_000L, spec.endMs - spec.beginMs)
        assertNull(spec.location)
        assertNull(spec.description)
    }

    @Test fun calendarDetailsAndAllDayFlagReachTheReviewedEditorOnly() {
        enable()
        val catalog = controller.server.dispatch("""{"jsonrpc":"2.0","id":1,"method":"tools/list"}""")
        val schema = (catalog as McpServer.Dispatch.Reply).line
        for (field in listOf("all_day", "location", "description")) assertTrue(schema.contains(field))
        val draft = mapOf("kind" to "calendar", "title" to "Team sync", "begin" to "2027-02-03",
            "location" to "Hall A & B", "description" to "Review 50% <literal>")
        onDraft = { p ->
            assertTrue(attempts.isEmpty())
            assertTrue(p.ticket.content.text.contains("Hall A & B"))
            assertTrue(p.ticket.content.text.contains("Review 50% <literal>"))
            assertTrue(p.choose(PromptChoice.ALLOW_ONCE))
        }
        val result = submit(Json.write(draft + ("all_day" to false)))
        val timed = attempts.single() as IntentSpec.Calendar
        assertFalse(timed.allDay)
        assertEquals(3_600_000L, timed.endMs - timed.beginMs)
        assertEquals("Hall A & B", timed.location)
        assertEquals("Review 50% <literal>", timed.description)
        assertFalse(result.contains("Hall A"))
        assertFalse(result.contains("Review 50%"))
        assertTrue(result.contains("Requested editor only"))
        enable()
        onDraft = { it.choose(PromptChoice.ALLOW_ONCE) }
        submit(Json.write(draft + ("all_day" to true)), valid.replace("\"run\"", "\"daily\""))
        val daily = attempts.last() as IntentSpec.Calendar
        assertTrue(daily.allDay)
        assertEquals(86_400_000L, daily.endMs - daily.beginMs)
    }

    @Test fun calendarRejectsHiddenFieldsLooseBooleansAndExtrasBeforeAdmission() {
        enable()
        val draft = mapOf("kind" to "calendar", "title" to "Meeting", "begin" to "2027-01-02")
        for (extra in listOf(
            mapOf("all_day" to 1), mapOf("all_day" to "false"), mapOf("location" to false),
            mapOf("location" to "A\u202eB"), mapOf("description" to "A\nB"),
            mapOf("description" to "x".repeat(257)), mapOf("attendees" to "someone"),
        )) submit(Json.write(draft + extra))
        submit(Json.write(mapOf("kind" to "dial", "number" to "123", "all_day" to true)))
        assertEquals("ready", controller.state())
        assertEquals(1, shown.size)
        assertTrue(attempts.isEmpty())
    }

    @Test fun smsOnlyOpensAConfirmedEmptyRecipientDraftInTheDefaultApp() {
        fun catalog() = (controller.server.dispatch("""{"jsonrpc":"2.0","id":1,"method":"tools/list"}""")
            as McpServer.Dispatch.Reply).line
        assertFalse(catalog().contains("sms_draft"))
        enable()
        assertTrue(catalog().contains("sms_draft"))
        target = "example.sms"
        defaultSms = target
        onDraft = { p ->
            assertEquals("origin", p.ticket.content.sessionId)
            assertTrue(p.ticket.content.text.contains(target))
            assertTrue(p.ticket.content.text.contains("Meet by 10? & #12"))
            assertTrue(attempts.isEmpty())
            assertTrue(p.choose(PromptChoice.ALLOW_ONCE))
        }
        val result = submit(sms)
        assertTrue(result, result.contains("Requested SMS editor only"))
        assertFalse(result.contains("Meet by 10"))
        val draft = attempts.single() as IntentSpec.SmsDraft
        assertEquals("Meet by 10? & #12", draft.text)
        assertNull(draft.number)
        val destination = DraftDestination.from(draft)!!
        assertEquals("android.intent.action.SENDTO", destination.action)
        assertEquals("smsto:", destination.uri)
        assertNull(DraftDestination.from(draft.copy(number = "+123456")))
        assertFalse(catalog().contains("sms_draft"))
    }

    @Test fun smsCannotAddressSendOrHideContent() {
        enable()
        val draft = mapOf("kind" to "sms_draft", "text" to "Hello")
        for (extra in listOf(
            mapOf("number" to "123"), mapOf("address" to "123"), mapOf("app" to "other"),
            mapOf("uri" to "smsto:123"), mapOf("component" to "other"), mapOf("send" to true),
            mapOf("text" to "A\u202eB"), mapOf("text" to "A\nB"), mapOf("text" to "x".repeat(257)),
        )) submit(Json.write(draft + extra))
        assertEquals("ready", controller.state())
        assertEquals(1, shown.size)
        assertTrue(attempts.isEmpty())
    }

    @Test fun smsRequiresTheSameVerifiedHandlerEvenAfterReview() {
        target = "example.sms"
        for ((i, pkg) in listOf(null, "other.sms").withIndex()) {
            enable()
            defaultSms = pkg
            val refused = submit(sms, valid.replace("\"run\"", "\"denied$i\""))
            assertTrue(refused, refused.contains("Cannot verify the default Android SMS app"))
            assertTrue(refused.contains("\"isError\":true"))
            assertFalse(refused.contains("Meet by 10"))
        }
        assertTrue(shown.none { it.ticket.content.sessionId != null })
        enable()
        defaultSms = target
        onDraft = { p -> defaultSms = "other.sms"; p.choose(PromptChoice.ALLOW_ONCE) }
        val changed = submit(sms)
        assertTrue(changed, changed.contains("Cannot verify the default Android SMS app"))
        assertTrue(changed.contains("\"isError\":true"))
        assertTrue(attempts.isEmpty())
    }

    @Test fun smsStillNeedsSpecificConsentAndNeverRetriesAStart() {
        target = "example.sms"
        defaultSms = target
        enable()
        onDraft = { it.choose(PromptChoice.REJECT) }
        submit(sms)
        assertTrue(attempts.isEmpty())
        enable()
        onDraft = { it.choose(PromptChoice.ALLOW_ONCE) }
        startFails = true
        val failed = submit(sms, valid.replace("\"run\"", "\"other\""))
        assertTrue(failed, failed.contains("Opening the SMS editor is unconfirmed"))
        assertTrue(failed.contains("\"isError\":true"))
        assertFalse(failed.contains("Meet by 10"))
        assertEquals(1, attempts.size)
        assertEquals("off", controller.state())
    }

    @Test fun mapSearchExposesOnlyAReviewedEncodedTextQuery() {
        fun catalog() = (controller.server.dispatch("""{"jsonrpc":"2.0","id":1,"method":"tools/list"}""")
            as McpServer.Dispatch.Reply).line
        assertFalse(catalog().contains("navigate"))
        enable()
        assertTrue(catalog().contains("navigate"))
        assertTrue(catalog().contains("destination"))
        target = "example.maps"
        onDraft = { p ->
            assertEquals("origin", p.ticket.content.sessionId)
            assertTrue(p.ticket.content.text.contains(target))
            assertTrue(p.ticket.content.text.contains("A & B+站/1?q=#x"))
            assertTrue(attempts.isEmpty())
            assertTrue(p.choose(PromptChoice.ALLOW_ONCE))
        }
        val result = submit(mapSearch)
        assertTrue(result, result.contains("Requested map search only"))
        val destination = DraftDestination.from(attempts.single())!!
        assertEquals("android.intent.action.VIEW", destination.action)
        assertEquals("geo:0,0?q=A%20%26%20B%2B%E7%AB%99%2F1%3Fq%3D%23x", destination.uri)
        assertFalse(catalog().contains("navigate"))
        assertEquals("off", controller.state())
    }

    @Test fun mapSearchCannotSupplyRoutesIdentifiersOrUndisclosedExtras() {
        enable()
        val query = mapOf("kind" to "navigate", "destination" to "A")
        for (extra in listOf(
            mapOf("lat" to 1, "lng" to 2), mapOf("map" to "amap"), mapOf("mode" to "drive"),
            mapOf("uri" to "intent://other"), mapOf("component" to "other"), mapOf("flags" to 1),
        )) {
            val result = submit(Json.write(query + extra))
            assertTrue(result, result.contains("Do not retry automatically"))
        }
        submit("""{"kind":"navigate","destination":"A\u202eB"}""")
        assertEquals("ready", controller.state())
        assertEquals(1, shown.size)
        assertTrue(attempts.isEmpty())
    }

    @Test fun mapSearchFailsClosedOnMissingHandlerRejectionAndFailedLaunch() {
        target = ""
        enable()
        val missing = submit(mapSearch)
        assertTrue(missing, missing.contains("No eligible foreground handler"))
        assertEquals(1, shown.size)
        target = "example.maps"
        enable()
        onDraft = { it.choose(PromptChoice.REJECT) }
        val rejected = submit(mapSearch, valid.replace("\"run\"", "\"denied\""))
        assertTrue(rejected, rejected.contains("Do not retry automatically"))
        assertTrue(attempts.isEmpty())
        enable()
        onDraft = { it.choose(PromptChoice.ALLOW_ONCE) }
        startFails = true
        val failed = submit(mapSearch, valid.replace("\"run\"", "\"failed\""))
        assertTrue(failed, failed.contains("Opening the map search is unconfirmed"))
        assertTrue(failed, failed.contains("\"isError\":true"))
        assertEquals(1, attempts.size)
        assertEquals("off", controller.state())
    }

    @Test fun rechecksResolvedUidAndHardRules() {
        enable()
        target = packageName
        submit()
        assertEquals(1, shown.size)
        target = "example.receiver"
        enable()
        onDraft = { p -> uid++; p.choose(PromptChoice.ALLOW_ONCE) }
        submit(caller = valid.replace("\"run\"", "\"next\""))
        assertTrue(attempts.isEmpty())
    }

    @Test fun rejectsCancellationTimeoutLockAndDenial() {
        enable()
        onDraft = { it.choose(PromptChoice.REJECT) }
        submit()
        enable()
        onDraft = { now += 120_000; it.choose(PromptChoice.ALLOW_ONCE) }
        submit(caller = valid.replace("\"run\"", "\"late\""))
        enable()
        onDraft = { it.choose(PromptChoice.ALLOW_ONCE) }
        beforeCommit = { visible = false }
        submit(caller = valid.replace("\"run\"", "\"locked\""))
        assertTrue(attempts.isEmpty())
    }

    @Test fun onlyExactRunEndOrRelayDisconnectRetiresItsAdmission() {
        enable()
        val pending = controller.admit(call() as McpServer.Dispatch.Call, relay)
        controller.end(McpServer.Dispatch.RunEnd(2,"other","run","other"))
        controller.disconnected(Any())
        assertEquals("pending", controller.state())
        controller.end(McpServer.Dispatch.RunEnd(2,"origin","run","other"))
        assertEquals("unavailable", controller.state())
        now += 30_001
        enable()
        pending.run()
        assertEquals("ready",controller.state())
        onDraft = { p ->
            controller.disconnected(relay)
            assertFalse(p.choose(PromptChoice.ALLOW_ONCE))
        }
        submit(caller = valid.replace("\"run\"", "\"new\""))
        assertTrue(attempts.isEmpty())
    }
}
