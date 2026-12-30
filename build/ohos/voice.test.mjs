import assert from "node:assert/strict"
import { readFileSync } from "node:fs"
import { stripTypeScriptTypes } from "node:module"
import test from "node:test"
import { runInNewContext } from "node:vm"

// Execute the same ArkTS call and recorder owners as the HAP. Only the OS,
// audio hardware and ArkWeb surface are substitutes.
const settle = () => new Promise(resolve => setImmediate(resolve))
const pcm = (value, count = 1) => new Uint8Array(new Int16Array(count * 320).fill(value).buffer)
function body(path) {
  const raw = readFileSync(new URL(path + ".ets", import.meta.url), "utf8")
  return stripTypeScriptTypes(raw, {mode: "transform"}).replace(/^import .*$/gm, "").replace(/^export /gm, "")
}
const source = [
  ...["VoiceTypes", "VoiceMicLease", "VoicePcm", "VoicePcmTap", "CallEnergyGate", "OhosCallCapture", "OhosCallRoute",
    "OhosSpeechCall", "OhosSpeechCallBackground", "OhosVoiceRecorder"].map(name =>
      body("../../app/ohos/entry/src/main/ets/plugins/" + name)),
  ...["DocumentRecord", "VoiceFrames", "DocumentVoice", "DocumentBridge"].map(name =>
    body("./app/entry/src/main/ets/" + name)),
].join("\n")

function device(options) {
  const context = { applicationInfo: { accessTokenId: 321, name: "local" }, abilityInfo: { name: "EntryAbility" } }
  const capturers = []
  const screen = {
    keep: false,
    getWindowProperties() { return { isKeepScreenOn: this.keep } },
    async setWindowKeepScreenOn(on) { this.keep = on },
  }
  const session = {
    active: false, on(_, fn) { this.lost = fn }, off() { this.lost = undefined },
    getDefaultOutputDevice() { return 0 }, async setDefaultOutputDevice() {},
    isAudioSessionActivated() { return this.active },
    async activateAudioSession() { this.active = true },
    async deactivateAudioSession() { this.active = false },
  }
  const audio = {
    AudioSamplingRate: { SAMPLE_RATE_16000: 16000 }, AudioChannel: { CHANNEL_1: 1 },
    AudioSampleFormat: { SAMPLE_FORMAT_S16LE: 1 }, AudioEncodingType: { ENCODING_TYPE_RAW: 0 },
    SourceType: { SOURCE_TYPE_VOICE_COMMUNICATION: 7, SOURCE_TYPE_VOICE_MESSAGE: 6 },
    InterruptHint: { INTERRUPT_HINT_STOP: 3, INTERRUPT_HINT_PAUSE: 2, INTERRUPT_HINT_MUTE: 6 },
    getAudioManager: () => ({ getSessionManager: () => session }),
    AudioConcurrencyMode: { CONCURRENCY_DEFAULT: 0 }, DeviceType: { EARPIECE: 1, SPEAKER: 2, DEFAULT: 0 },
    async createAudioCapturer({ streamInfo, capturerInfo }) {
      const listeners = new Map()
      const mic = {
        source: capturerInfo.source, releases: 0,
        on(key, fn) { listeners.set(key, fn) }, off(key) { listeners.delete(key) },
        getStreamInfoSync: () => streamInfo, getOverflowCountSync: () => 0,
        async start() { await options.start?.() }, async stop() {}, async release() { this.releases++ },
        data(bytes) { listeners.get("readData")?.(bytes.buffer); bytes.fill(0) },
        interrupt() { listeners.get("audioInterrupt")?.({ hintType: 3 }) },
      }
      capturers.push(mic)
      return mic
    },
  }
  const handlers = new Map()
  const bgTasks = {
    started: [], stopped: [],
    BackgroundTaskMode: { MODE_AUDIO_PLAYBACK: 2, MODE_AUDIO_RECORDING: 3 },
    BackgroundTaskSubmode: { SUBMODE_NORMAL_NOTIFICATION: 2 }, ContinuousTaskRequest: class {},
    on(key, fn) { handlers.set(key, fn) }, off(key) { handlers.delete(key) },
    cancel(id) { handlers.get("continuousTaskCancel")({ id }) },
    suspend(id) { handlers.get("continuousTaskSuspend")({ continuousTaskId: id }) },
    async startBackgroundRunning(ctx, request) {
      assert.equal(ctx, context)
      if (options.bgStartFail) throw Error("background unavailable")
      await options.bgStart?.()
      this.started.push({ modes: [...request.backgroundTaskModes] })
      return { continuousTaskId: 101 }
    },
    async stopBackgroundRunning(ctx, id) { this.stopped.push({ctx, id}) },
  }
  return { context, handlers, capturers, screen, session, bgTasks, audio }
}

function setup(options = {}) {
  const f = device(options)
  const ability = { context: f.context }
  const output = [], updates = []
  let timer, url
  const manager = {
    async checkAccessToken(token, permission) {
      assert.equal(token, 321)
      assert.equal(permission, "ohos.permission.MICROPHONE")
      await options.check?.()
      return options.granted === false ? -1 : 0
    },
    async requestPermissionsFromUser(context, permissions) {
      assert.equal(context, f.context)
      assert.deepEqual([...permissions], ["ohos.permission.MICROPHONE"])
      return options.prompt()
    },
  }
  const { DocumentBridge, DocumentRecord, DocumentVoice, PAGE_URL } = runInNewContext(
    source + "\n({DocumentBridge, DocumentRecord, DocumentVoice, PAGE_URL})", {
      audio: f.audio, canIUse: () => true, window: { getLastWindow: async () => f.screen },
      systemDateTime: { getUptime: () => 0, TimeType: { STARTUP: 0 } },
      backgroundTaskManager: f.bgTasks,
      wantAgent: { OperationType: { START_ABILITY: 2 }, WantAgentFlags: { CONSTANT_FLAG: 1 }, getWantAgent: async x => x },
      abilityAccessCtrl: { createAtManager: () => manager, GrantStatus: { PERMISSION_GRANTED: 0 } },
      util: { Base64Helper: class { encodeToStringSync(bytes) { return Buffer.from(bytes).toString("base64") } } },
      engine: { voiceCall(owner, on) { assert.equal(owner, ability); updates.push(on) } },
      setInterval(fn, delay) { assert.equal(delay, 5000); timer = fn; return 1 },
      clearInterval() { timer = undefined },
    })
  const bridge = new DocumentBridge(() => ({ send: assert.fail, close() {} }), () => url, async script => {
    runInNewContext(script, { window: { dshReceive(raw) {
      const { event, data } = JSON.parse(raw)
      assert.equal(event, "voice:call")
      output.push(data)
    } } })
  }, assert.fail, send => new DocumentVoice(f.context, send))
  const show = () => { DocumentRecord.foreground(f.context); DocumentVoice.foreground(ability) }
  const hide = () => { DocumentRecord.background(f.context); DocumentVoice.background(ability) }
  const begin = (page = PAGE_URL) => bridge.begin(url = page)
  const send = command => bridge.send("voice:" + command)
  begin()
  show()
  return { ...f, record: new DocumentRecord(f.context), bridge, output, updates, show, hide, begin, send, tick: () => timer?.(),
    destroy: () => DocumentVoice.destroy(ability), navigate: () => { url += "#away" } }
}

test("exact document, only after foreground grant, with one packet in flight per interval", async () => {
  const f = setup()
  f.begin("resource://rawfile/web/index.html#other")
  assert.equal(f.send("start:1"), false)
  f.begin()
  for (const bad of ["foreground:0", "start:1:1", "start:1x", "unknown:1"]) assert.equal(f.send(bad), false)
  f.send("foreground:1")
  await settle()
  assert.deepEqual(f.output, ["ready:1"])
  assert.equal(f.bgTasks.started.length, 0)
  const mic = f.capturers[0]
  assert.equal(mic.source, 7)
  mic.data(pcm(120))
  f.send("listen:1:1")
  mic.data(pcm(-320, 10))
  await settle()
  const packet = "pcm:1:1:" + Buffer.from(pcm(-320, 5)).toString("base64")
  assert.equal(f.output[1], packet)
  f.send("ack:1:2")
  assert.equal(f.output.length, 2)
  f.send("ack:1:1")
  assert.equal(f.output[2], packet)
  f.send("idle:1:2")
  f.send("confirm:1:2")
  await settle()
  assert.equal(f.output.at(-1), "confirmed:1:2")
  f.hide()
  await settle()
  assert.equal(f.output.at(-1), "cancel:1")
  assert.equal(mic.releases, 1)
  assert.equal(f.screen.keep, false)
  f.send("foreground:2")
  assert.equal(f.output.at(-1), "cancel:2")
  assert.equal(f.capturers.length, 1)
})

test("approved call continues with its engine, mute clears old samples and hangup drops the grant", async () => {
  const f = setup()
  f.send("start:1")
  await settle()
  assert.deepEqual(f.output, ["ready:1"])
  assert.deepEqual(f.bgTasks.started[0].modes, [3, 2])
  assert.deepEqual(f.updates, [true])
  f.hide()
  f.tick()
  f.send("alive:1")
  f.send("listen:1:1")
  const mic = f.capturers[0]
  mic.data(pcm(1234, 4))
  await settle()
  f.send("mute:1")
  mic.data(pcm(1234, 5))
  f.send("idle:1:2")
  f.send("unmute:1")
  f.send("listen:1:3")
  mic.data(pcm(3, 5))
  await settle()
  assert.deepEqual(f.output.slice(1), ["check:1", "muted:1", "unmuted:1",
    "pcm:1:3:" + Buffer.from(pcm(3, 5)).toString("base64")])
  f.send("stop:1")
  await settle()
  assert.deepEqual(f.updates, [true, false])
  assert.deepEqual(f.bgTasks.stopped.map(task => task.id), [101])
  assert.equal(mic.releases, 1)
  assert.equal(f.session.active, false)
})

test("permission and task denial never report ready, pending grants cannot leave the foreground", async () => {
  for (const state of ["microphone", "task", "grant", "pending"]) {
    const wait = Promise.withResolvers()
    const options = { granted: !["microphone", "grant"].includes(state), bgStartFail: state === "task",
      prompt: () => wait.promise, bgStart: () => state === "pending" ? wait.promise : undefined }
    const f = setup(options)
    f.send("start:1")
    await settle()
    if (state === "grant" || state === "pending") f.hide()
    options.granted = true
    wait.resolve({ permissions: ["ohos.permission.MICROPHONE"], authResults: [state === "microphone" ? -1 : 0] })
    await settle()
    assert.deepEqual(f.output, [state === "microphone" || state === "task" ? "denied:1" : "cancel:1"])
    assert.deepEqual(f.updates, [])
    assert.equal(f.capturers.length, state === "task" || state === "pending" ? 1 : 0)
    if (f.capturers.length) assert.equal(f.capturers[0].releases, 1)
    assert.equal(f.bgTasks.stopped.length, state === "pending" ? 1 : 0)
  }
})

test("task loss, interruption, permission loss, frozen page and destruction retire only the owner", async () => {
  for (const reason of ["suspend", "cancel", "audio", "permission", "freeze", "destroy", "reload", "navigate"]) {
    const options = {}
    const f = setup(options)
    f.send("start:1")
    await settle()
    f.hide()
    f.send("listen:1:1")
    f.bgTasks.cancel(12)
    assert.deepEqual(f.output, ["ready:1"])
    if (reason === "audio") f.capturers[0].interrupt()
    else if (reason === "permission") { options.granted = false; f.tick() }
    else if (reason === "freeze") { f.tick(); f.tick() }
    else if (reason === "destroy") f.destroy()
    else if (reason === "reload") f.begin()
    else if (reason === "navigate") { f.navigate(); f.tick() }
    else f.bgTasks[reason](101)
    await settle()
    assert.deepEqual(f.updates, [true, false], reason)
    assert.equal(f.capturers[0].releases, 1, reason)
    assert.equal(f.bgTasks.stopped.length, reason === "cancel" ? 0 : 1, reason)
    assert.equal(f.handlers.size, 0)
    if (["reload", "navigate"].includes(reason)) assert.deepEqual(f.output, ["ready:1"])
    else assert.equal(f.output.at(-1), reason === "permission" ? "denied:1" : "cancel:1")
  }
})

test("dictation and calls never share a microphone", async () => {
  const f = setup()
  const record = op => f.record.execute("record." + op, JSON.stringify({ id: "input", seconds: op === "start" ? 20 : 0 }))
  assert.equal((await record("start")).error, "")
  f.send("foreground:1")
  await settle()
  assert.equal(f.output.at(-1), "cancel:1")
  assert.equal(f.capturers[0].releases, 0)
  assert.equal((await record("cancel")).error, "")
  f.send("foreground:2")
  await settle()
  assert.equal(f.output.at(-1), "ready:2")
  assert.equal((await record("start")).error, "speech/busy")
  assert.equal(f.capturers.length, 2)
  f.send("stop:2")
  await settle()
  assert.equal(f.capturers[1].releases, 1)
})

test("submission requires both the last unmuted interval and live permission", async () => {
  for (const cause of ["mute", "permission", "stale"]) {
    const options = {}
    const f = setup(options)
    f.send("foreground:1")
    await settle()
    f.send("listen:1:1")
    f.capturers[0].data(pcm(10, 5))
    await settle()
    f.send("idle:1:2")
    f.send("confirm:1:2")
    await settle()
    assert.equal(f.output.at(-1), "confirmed:1:2")
    if (cause === "mute") { f.send("mute:1"); f.send("unmute:1") }
    if (cause === "permission") options.granted = false
    f.send(cause === "stale" ? "confirm:1:1" : "confirm:1:2")
    await settle()
    assert.equal(f.output.at(-1), cause === "permission" ? "denied:1" : "cancel:1")
    assert.equal(f.capturers[0].releases, 1)
  }
})

for (const result of ["resolve", "reject"]) test("a late permission " + result + " cannot confirm muted speech or end the next interval", async () => {
  const options = {}
  const f = setup(options)
  f.send("foreground:1")
  await settle()
  f.send("listen:1:1")
  f.capturers[0].data(pcm(10, 5))
  await settle()
  const check = Promise.withResolvers()
  options.check = () => check.promise
  f.send("idle:1:2")
  f.send("confirm:1:2")
  f.send("mute:1")
  f.send("unmute:1")
  f.send("listen:1:3")
  check[result]()
  await settle()
  assert.equal(f.output.at(-1), "unmuted:1")
  f.capturers[0].data(pcm(10, 5))
  await settle()
  assert.match(f.output.at(-1), /^pcm:1:3:/)
  f.send("stop:1")
  await settle()
})

test("missing PCM acknowledgment stops capture even if the renderer still answers checks", async () => {
  const f = setup()
  f.send("start:1")
  await settle()
  f.send("listen:1:1")
  for (let i = 0; i < 22; ++i) {
    f.capturers[0].data(pcm(2, 5))
    await settle()
  }
  assert.equal(f.output.filter(value => value.startsWith("pcm:")).length, 1)
  assert.equal(f.output.at(-1), "cancel:1")
  assert.equal(f.capturers[0].releases, 1)
  assert.equal(f.bgTasks.stopped.length, 1)
})
