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
  const alerts = new Alerts({
    abilityInfo: {bundleName: "dsh.test", name: "EntryAbility"},
    resourceManager: {getStringByNameSync: name => name},
  })
  const execute = (action, option = false) => alerts.execute(action, JSON.stringify({key, proof: "f".repeat(64), option}))
  return {manager, agent, alerts, Alerts, published, cancelled, prompts, execute}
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
    assert.equal(await alerts.execute("question", JSON.stringify({key, proof})), "ok")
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
    channel.close()
    closed.resolve()
    assert.equal(channel.send("{}"), false)
  })
}
