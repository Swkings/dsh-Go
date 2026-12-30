const assert = require("node:assert/strict")
const {createHmac, randomBytes} = require("node:crypto")
const {readFileSync} = require("node:fs")
const {stripTypeScriptTypes} = require("node:module")
const {join} = require("node:path")
const {test} = require("node:test")
const vm = require("node:vm")

const file = join(__dirname, "app/entry/src/main/ets/DocumentAlerts.ets")
const source = stripTypeScriptTypes(readFileSync(file, "utf8")).replace(/^import .*$/gm, "").replace(/^export /gm, "")
const key = "a".repeat(64)
const label = "dsh-go.chat:" + key

async function send(alerts, action, command, accepted = true) {
  const replies = []
  await alerts.execute(action, JSON.stringify(command), state => { replies.push(state); return accepted }, () => true)
  assert.equal(replies.length, 1)
  return replies[0]
}

function fixture() {
  const published = [], cancelled = [], prompts = []
  let slot = null
  const manager = {
    SlotType: {SERVICE_INFORMATION: 9}, SlotLevel: {LEVEL_NONE: 0},
    ContentType: {NOTIFICATION_CONTENT_BASIC_TEXT: 1},
    enabled: false,
    async isNotificationEnabled() { return this.enabled },
    async requestEnableNotification() { prompts.push("ask"); throw {code: 1600004} },
    async openNotificationSettingsWithResult() { prompts.push("settings"); this.enabled = true },
    async getSlot() { return slot },
    async addSlot() { slot = {enabled: true, notificationLevel: 2} },
    async getActiveNotifications() { return [{id: 0, label}, {id: 7, label}, {id: 0, label: "live"}] },
    async cancel(id, tag) { cancelled.push([id, tag]) },
    async publish(notice) { published.push(notice) },
  }
  const agent = {
    OperationType: {START_ABILITY: 3}, WantAgentFlags: {CONSTANT_FLAG: 7},
    async getWantAgent(info) { return info },
  }
  const Alerts = vm.runInNewContext(source + "\nDocumentAlerts", {notificationManager: manager, wantAgent: agent},
    {filename: file})
  const context = {
    abilityInfo: {bundleName: "dsh.test", name: "EntryAbility"},
    resourceManager: {getStringByNameSync: name => name},
  }
  const alerts = new Alerts(context)
  const execute = (action, option = false, accepted = true) =>
    send(alerts, action, {key, proof: "f".repeat(64), option}, accepted)
  return {manager, agent, alerts, Alerts, context, published, cancelled, prompts, execute}
}

test("only an explicit gesture opens one permission dialog and the slot is checked separately", async () => {
  const {manager, alerts, prompts, execute} = fixture()
  alerts.attach(assert.fail)
  assert.equal(await execute("permission"), "denied")
  assert.equal(await execute("approval"), "denied")
  assert.deepEqual(prompts, [])
  assert.equal(await execute("permission", true), "denied")
  assert.deepEqual(prompts, ["ask"])
  assert.equal(await execute("permission"), "denied")
  assert.equal(await execute("permission", true), "granted")
  assert.deepEqual(prompts, ["ask", "settings"])
  const slot = await manager.getSlot()
  slot.enabled = false
  assert.equal(await execute("permission", true), "disabled")
  slot.enabled = true
  slot.notificationLevel = 0
  assert.equal(await execute("question"), "disabled")
  for (const [code, expected] of [[801, "unsupported"], [1600013, "pending"], [1600018, "pending"], [1600001, "failed"]]) {
    manager.isNotificationEnabled = async () => { throw {code} }
    assert.equal(await execute("permission"), expected)
  }
})

test("posts expose generic summaries, an immutable review route and no approval operation", async () => {
  const {manager, agent, alerts, published, cancelled, execute} = fixture()
  manager.enabled = true
  alerts.attach(assert.fail)
  for (const action of ["completed", "failed", "stopped", "approval", "question"]) {
    const silent = action === "approval"
    assert.equal(await execute(action, silent), "ok")
    const item = published.pop()
    assert.equal(item.id, 0)
    assert.equal(item.label, label)
    assert.equal(item.notificationSlotType, manager.SlotType.SERVICE_INFORMATION)
    assert.equal(item.content.normal.text, "chat_alert_" + action)
    assert.equal(item.tapDismissed && item.isAlertOnce, true)
    assert.equal(item.actionButtons, undefined)
    assert.equal(item.wantAgent.actionType, agent.OperationType.START_ABILITY)
    assert.equal(item.wantAgent.actionFlags[0], agent.WantAgentFlags.CONSTANT_FLAG)
    assert.equal(item.wantAgent.wants[0].abilityName, "EntryAbility")
    assert.equal(item.wantAgent.wants[0].uri, "dshgo://chat-alert/" + key)
    if (silent) assert.deepEqual(Object.values(item.notificationFlags), [2, 2, 2])
    else assert.equal(item.notificationFlags, undefined)
  }
  assert.equal(await execute("approve"), "failed")
  assert.equal(await execute("dismiss"), "ok")
  assert.equal(await execute("clear"), "ok")
  assert.deepEqual(cancelled, [[0, label], [0, label]])
  agent.getWantAgent = async () => { alerts.close() }
  assert.equal(await execute("completed"), "failed")
  assert.deepEqual(published, [])
})

test("one ordinary progress entry moves between signed targets, leaving normal prompts alone", async () => {
  const {manager, alerts, Alerts, cancelled, execute} = fixture()
  manager.enabled = true
  const active = new Map()
  const taps = []
  alerts.attach(raw => { taps.push(JSON.parse(raw).chatAlertClick.key); return true })
  manager.getActiveNotifications = async () => [...active.values(), {id: 0, label: "other"}, {id: 5, label}]
  manager.publish = async notice => active.set(notice.label, notice)
  manager.cancel = async (id, tag) => { cancelled.push([id, tag]); active.delete(tag) }
  assert.equal(await execute("approval"), "ok")
  const progress = "dsh-go.chat:live"
  for (const [action, digit, text] of [
    ["live.running", "a", "running"], ["live.approval", "b", "waiting"], ["live.question", "c", "waiting"],
  ]) {
    const target = digit.repeat(64)
    assert.equal(await send(alerts, action, {key: target, proof: "f".repeat(64), option: false}), "ok")
    assert.deepEqual([...active.keys()], [label, progress])
    const item = active.get(progress)
    assert.equal(item.id, 0)
    assert.equal(item.isAlertOnce, true)
    assert.deepEqual({...item.notificationFlags}, {soundEnabled: 2, vibrationEnabled: 2, bannerEnabled: 2})
    assert.equal(item.actionButtons, undefined)
    assert.equal(item.content.normal.text, "chat_progress_" + text)
    assert.equal(item.notificationSlotType, manager.SlotType.SERVICE_INFORMATION)
    assert.equal(Alerts.receive(item.wantAgent.wants[0]), true)
    assert.equal(taps.pop(), target)
  }
  assert.equal(await execute("live.completed"), "failed")
  assert.equal(await send(alerts, "live.clear", {}), "ok")
  assert.equal(await send(alerts, "live.clear", {}), "ok")
  assert.deepEqual(cancelled, [[0, progress]])
  assert.deepEqual([...active.keys()], [label])
  assert.equal(await execute("live.running", false, false), "ok")
  assert.deepEqual([...active.keys()], [label])
  assert.equal(await execute("live.question"), "ok")
  assert.equal(await send(alerts, "clear", {}), "ok")
  assert.deepEqual(cancelled.slice(2), [[0, label], [0, progress]])
  assert.equal(active.size, 0)
})

test("a queued or preparing alert which expired in Go never reaches the tray", async () => {
  const {manager, agent, alerts, published} = fixture()
  manager.enabled = true
  const draft = readFileSync(join(__dirname, "app/entry/src/main/ets/DraftChannel.ets"), "utf8")
  const Draft = vm.runInNewContext(stripTypeScriptTypes(draft).replace(/^export /gm, "") + "\nDraftChannel")
  const started = Promise.withResolvers(), finish = Promise.withResolvers()
  manager.getActiveNotifications = () => { started.resolve(); return finish.promise }
  const pending = new Set(), calls = new Map()
  let receive
  const doc = new Draft(null, callback => {
    receive = callback
    return {complete(raw) {
      const msg = JSON.parse(raw)
      if (msg.chatAlertPending) return pending.has(msg.chatAlertPending)
      calls.get(msg.id).resolve(msg.state)
      return pending.delete(msg.id)
    }, close() {}}
  }, null, undefined, undefined, undefined, undefined, alerts)
  const post = (id, action) => {
    const done = Promise.withResolvers()
    calls.set(id, done)
    pending.add(id)
    receive(JSON.stringify({id, action, value: JSON.stringify({key, proof: "e".repeat(64)})}))
    return done.promise
  }
  const sweep = post("sweep", "alert.clear")
  await started.promise
  const queued = post("queued", "alert.approval")
  pending.delete("queued")
  finish.resolve([])
  assert.equal(await sweep, "ok")
  assert.equal(await queued, "failed")
  agent.getWantAgent = async info => { pending.delete("preparing"); return info }
  assert.equal(await post("preparing", "alert.question"), "failed")
  assert.deepEqual(published, [])
  assert.equal(await post("current", "alert.completed"), "ok")
  assert.equal(published.length, 1)
  doc.close()
})

test("a new document can take a rejected tap and check permission while the retired page waits", async () => {
  const {manager, alerts, Alerts, context, execute} = fixture()
  alerts.attach(() => false)
  const started = Promise.withResolvers(), finish = Promise.withResolvers()
  manager.requestEnableNotification = async () => { started.resolve(); await finish.promise }
  const prompt = execute("permission", true)
  await started.promise
  Alerts.receive({action: "dsh.go.CHAT_ALERT", parameters: {chatAlertKey: key, chatAlertProof: "e".repeat(64)}})
  alerts.close()
  const next = new Alerts(context), taps = []
  next.attach(raw => { taps.push(JSON.parse(raw).chatAlertClick.key); return true })
  assert.deepEqual(taps, [key])
  assert.equal(await send(next, "permission", {}), "denied")
  finish.resolve()
  await prompt
  next.close()
})

test("a timed out post is withdrawn before its label is reused", async () => {
  const {manager, alerts, execute} = fixture()
  manager.enabled = true
  alerts.attach(assert.fail)
  const started = Promise.withResolvers(), finish = Promise.withResolvers()
  const order = []
  manager.publish = async notice => {
    order.push(notice.content.normal.text)
    started.resolve()
    await finish.promise
  }
  manager.cancel = async (id, tag) => order.push([id, tag])
  const expired = execute("completed", false, false)
  await started.promise
  const current = execute("question")
  await new Promise(resolve => setImmediate(resolve))
  assert.deepEqual(order, ["chat_alert_completed"])
  finish.resolve()
  assert.equal(await expired, "ok")
  assert.equal(await current, "ok")
  assert.deepEqual(order, ["chat_alert_completed", [0, label], "chat_alert_question"])
})

test("retiring a document serializes cleanup with in-flight publication and its replacement", async () => {
  const {manager, Alerts, alerts, context, execute} = fixture()
  manager.enabled = true
  alerts.attach(assert.fail)
  const started = Promise.withResolvers(), finish = Promise.withResolvers()
  const active = []
  const order = []
  manager.getActiveNotifications = async () => [...active]
  manager.publish = async notice => {
    started.resolve()
    await finish.promise
    order.push(notice.content.normal.text)
    active.push(notice)
  }
  manager.cancel = async (id, tag) => {
    order.push([id, tag])
    active.length = 0
  }
  const old = execute("failed", false, false)
  await started.promise
  const queued = execute("stopped")
  alerts.close()
  const next = new Alerts(context)
  next.attach(assert.fail)
  alerts.close()
  const fresh = send(next, "approval", {key, proof: "b".repeat(64)})
  finish.resolve()
  await old
  assert.equal(await queued, "failed")
  assert.equal(await fresh, "ok")
  assert.deepEqual(order, ["chat_alert_failed", [0, label], "chat_alert_approval"])
  assert.equal(active.length, 1)
})

test("a swiped notification does not block cleanup of other conversation alerts", async () => {
  const {manager, alerts, execute, cancelled} = fixture()
  const next = "dsh-go.chat:" + "b".repeat(64)
  alerts.attach(assert.fail)
  manager.getActiveNotifications = async () => [
    {id: 0, label}, {id: 0, label: "dsh-go.chat:unrelated"}, {id: 0, label: next},
  ]
  manager.cancel = async (id, tag) => {
    if (tag === label) throw {code: 1600007}
    cancelled.push([id, tag])
  }
  assert.equal(await execute("clear"), "ok")
  assert.deepEqual(cancelled, [[0, next]])
})

test("a pending permission prompt cannot postpone clearing this app's notifications", async () => {
  const {manager, alerts, execute, cancelled} = fixture()
  alerts.attach(assert.fail)
  const started = Promise.withResolvers(), finish = Promise.withResolvers()
  manager.requestEnableNotification = async () => { started.resolve(); await finish.promise }
  const prompt = execute("permission", true)
  await started.promise
  assert.equal(await execute("clear"), "ok")
  assert.deepEqual(cancelled, [[0, label]])
  finish.resolve()
  assert.equal(await prompt, "denied")
})

module.exports = function register(page, drafts, addon, launch) {
  test("only a signed native tap reaches Wails through the private document channel", {timeout: 10000}, async t => {
    const {manager, alerts, Alerts, published, cancelled, prompts} = fixture()
    const {vault, DraftChannel} = await drafts(t)
    const secret = randomBytes(32).toString("hex")
    await vault.write("wails.chat-alert-signing-v1", secret, () => {})
    const proof = createHmac("sha256", secret).update(key).digest("hex")
    const want = {action: "dsh.go.CHAT_ALERT", parameters: {chatAlertKey: key, chatAlertProof: proof}}
    assert.equal(Alerts.receive({action: "share"}), false)
    assert.equal(Alerts.receive(want), true)
    const {call, channel, event} = page(t, listener => new DraftChannel(vault,
      (receive, engine) => addon.open(listener, receive, engine), null, undefined, undefined, undefined, undefined, alerts))
    const cold = event("chat:alert-click")
    if (!await call("TakeChatAlertClick")) {
      await cold
      assert.equal(await call("TakeChatAlertClick"), key)
    }
    assert.equal(await call("TakeChatAlertClick"), "")
    assert.equal(channel.send(JSON.stringify({chatAlertClick: {key, proof}})), false)
    assert.equal(await call("ChatAlertPermission", false), "denied")
    assert.deepEqual(prompts, [])
    assert.equal(await call("ChatAlertPermission", true), "denied")
    assert.equal(await call("ChatAlertPermission", true), "granted")
    assert.equal(await send(alerts, "question", {key, proof}), "ok")
    const warm = event("chat:alert-click")
    Alerts.receive(published[0].wantAgent.wants[0])
    await warm
    assert.equal(await call("TakeChatAlertClick"), key)
    assert.equal(await call("TakeChatAlertClick"), "")
    await call("CloseChatBanner", "0", key)
    await assert.rejects(call("ResolveChatAlert", "0", key), /dsh\/disconnected/)
    await call("Connect", launch)
    const id = await call("PromptConnection")
    await call("SyncChatAlerts", id, true, "", {enabled: false})
    await call("SyncChatAlerts", id, true, "", {enabled: false})
    assert.deepEqual(cancelled, [[0, label]])
    manager.enabled = false
    const opened = Promise.withResolvers(), closed = Promise.withResolvers()
    manager.openNotificationSettingsWithResult = () => { opened.resolve(); return closed.promise }
    call("ChatAlertPermission", true).then(assert.fail, assert.fail)
    await opened.promise
    assert.equal(await call("ChatAlertPermission", false), "pending")
    const cleared = Promise.withResolvers()
    manager.cancel = async (id, tag) => cleared.resolve([id, tag])
    channel.close()
    assert.deepEqual(await cleared.promise, [0, label])
    closed.resolve()
    assert.equal(channel.send("{}"), false)
  })
}
