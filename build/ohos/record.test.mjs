import assert from "node:assert/strict"
import { readFileSync } from "node:fs"
import { stripTypeScriptTypes } from "node:module"
import test from "node:test"
import { setImmediate } from "node:timers/promises"
import { runInNewContext } from "node:vm"

// Run the original recorder, format checks, PCM limits and lease. Only the
// SDK permission dialog, AudioCapturer and utility encoder are substitutes.
function source(file) {
  const text = readFileSync(new URL(file + ".ets", import.meta.url), "utf8")
  return stripTypeScriptTypes(text).replace(/^import .*$/gm, "").replace(/^export /gm, "")
}
const plugins = "../../app/ohos/entry/src/main/ets/plugins/"
const main = "./app/entry/src/main/ets/"
const script = [
  ...["VoiceTypes", "VoiceMicLease", "VoicePcm", "VoicePcmTap", "OhosVoiceRecorder"].map(name => source(plugins + name)),
  source(main + "DocumentRecord"), source(main + "DraftChannel"), "({ DocumentRecord, DraftChannel })",
].join("\n")
const microphone = "ohos.permission.MICROPHONE"
const yes = { permissions: [microphone], authResults: [0] }
const ok = { error: "", length: 0 }
const interrupted = { error: "speech/interrupted", length: 0 }

function setup(options = {}) {
  const context = { applicationInfo: { accessTokenId: 12 } }
  const counters = { checks: 0, prompts: 0, starts: 0, releases: 0, encodes: 0 }
  const manager = {
    async checkAccessToken(token, permission) {
      assert.equal(token, 12)
      assert.equal(permission, microphone)
      counters.checks++
      return options.check ? options.check(counters.checks) : 0
    },
    async requestPermissionsFromUser(owner, permissions) {
      assert.equal(owner, context)
      assert.deepEqual(Array.from(permissions), [microphone])
      counters.prompts++
      return options.prompt ? options.prompt() : yes
    },
  }
  const listeners = new Map()
  const audio = {
    AudioSamplingRate: { SAMPLE_RATE_16000: 16000 }, AudioChannel: { CHANNEL_1: 1 },
    AudioSampleFormat: { SAMPLE_FORMAT_S16LE: 1 }, AudioEncodingType: { ENCODING_TYPE_RAW: 0 },
    SourceType: { SOURCE_TYPE_VOICE_MESSAGE: 7 }, InterruptHint: { INTERRUPT_HINT_STOP: 2 },
    async createAudioCapturer({ streamInfo }) {
      await options.open?.()
      return {
        on: (key, fn) => listeners.set(key, fn),
        off: key => listeners.delete(key),
        getStreamInfoSync: () => streamInfo,
        getOverflowCountSync: () => options.overflow ?? 0,
        async start() {
          counters.starts++
          await options.start?.()
        },
        async stop() {},
        async release() {
          counters.releases++
          await options.release?.(counters.releases)
        },
      }
    },
  }
  const util = { Base64Helper: class {
    async encodeToString(wav) {
      counters.encodes++
      await options.encode?.()
      return Buffer.from(wav).toString("base64")
    }
  } }
  const { DocumentRecord, DraftChannel } = runInNewContext(script, {
    abilityAccessCtrl: { createAtManager: () => manager, GrantStatus: { PERMISSION_GRANTED: 0 } }, audio, util,
  })
  function open(engine = null) {
    let receive, serial = 0, closes = 0
    const pending = new Map()
    const channel = new DraftChannel(null, (callback, enabled) => {
      assert.equal(enabled, engine !== null)
      receive = callback
      return {
        close() { closes++ },
        send: assert.fail,
        complete(raw) {
          const { id, state } = JSON.parse(raw)
          assert.ok(pending.has(id), "one receipt per native command")
          pending.get(id)(state)
          pending.delete(id)
          return true
        },
      }
    }, engine, undefined, new DocumentRecord(context))
    const call = (op, id = "a", seconds = op === "start" ? 1 : 0) => new Promise(resolve => {
      const sequence = String(++serial)
      pending.set(sequence, resolve)
      receive(JSON.stringify({ id: sequence, action: "record." + op, value: JSON.stringify({ id, seconds }) }))
    })
    return { call, channel, pending, closes: () => closes }
  }
  return {
    counters, open, listeners,
    show: () => DocumentRecord.foreground(context),
    hide: () => DocumentRecord.background(context),
    silence: bytes => listeners.get("readData")(new ArrayBuffer(bytes)),
  }
}

test("both HAPs keep stopped WAV private until the matching one-time take", async () => {
  for (const engine of [null, assert.fail]) {
    const f = setup()
    const { call, channel } = f.open(engine)
    assert.deepEqual(await call("start"), interrupted)
    assert.equal(f.counters.checks, 0)
    f.show()
    for (const duration of [-1, 0, 0.5, 601, "1"])
      assert.equal((await call("start", "a", duration)).error, "speech/invalid-audio")
    assert.equal((await call("start", "")).error, "speech/invalid-audio")
    assert.equal(f.counters.checks, 0)
    assert.deepEqual(await call("start", "a", 600), ok)
    assert.equal((await call("start", "b")).error, "speech/busy")
    assert.equal((await call("stop", "a", 1)).error, "speech/invalid-audio")
    assert.deepEqual(await call("stop", "b"), interrupted)
    assert.deepEqual(await call("cancel", "b"), ok)
    assert.deepEqual(await call("take"), interrupted)
    f.silence(9600)
    assert.deepEqual(await call("stop"), { error: "", length: 9644 })
    assert.equal(f.counters.encodes, 0)
    assert.equal(f.counters.releases, 1)
    assert.equal((await call("stop")).error, "speech/busy")
    assert.equal((await f.open().call("start")).error, "speech/busy")
    assert.deepEqual(await call("take", "b"), interrupted)
    const [first, second] = await Promise.all([call("take"), call("take")])
    assert.equal(first.length, 9644)
    assert.equal(first.error, "")
    const wav = Buffer.from(first.audio, "base64")
    assert.equal(wav.length, 9644)
    assert.equal(wav.readUInt32LE(24), 16000)
    assert.ok(wav.subarray(44).every(byte => !byte))
    assert.deepEqual(second, interrupted)
    assert.deepEqual(await call("take"), interrupted)
    assert.equal(f.counters.encodes, 1)
    assert.equal(f.counters.prompts, 0)
    channel.close()
  }
})

test("only an exact microphone grant followed by OS confirmation enables capture", async () => {
  for (const answer of [null, { ...yes, authResults: [-1] }, { ...yes, permissions: ["ohos.permission.CAMERA"] },
    { permissions: [microphone, microphone], authResults: [0, 0] }, yes]) {
    const f = setup({ check: () => -1, prompt: () => answer })
    f.show()
    const { call } = f.open()
    assert.equal((await call("start")).error, "speech/permission-denied")
    assert.equal(f.counters.prompts, 1)
    assert.equal(f.counters.starts, 0)
  }
  const f = setup({ check: count => count === 1 ? -1 : 0 })
  f.show()
  const { call } = f.open()
  assert.deepEqual(await call("start"), ok)
  assert.equal(f.counters.checks, 2)
  assert.deepEqual(await call("cancel"), ok)
  assert.deepEqual(await call("cancel"), ok)
  assert.equal(f.counters.releases, 1)
})

test("background, cancellation and document retirement fence late grants and native starts", async () => {
  for (const stage of ["check", "prompt", "open", "start"]) {
    for (const end of ["hide", "close", "cancel"]) {
      const wait = Promise.withResolvers()
      const f = setup({ check: () => stage === "prompt" ? -1 : 0, [stage]: () => wait.promise })
      f.show()
      const current = f.open()
      const starting = current.call("start")
      await setImmediate()
      if (end === "hide") { f.hide(); f.show() }
      if (end === "close") current.channel.close()
      const cancelled = end === "cancel" ? current.call("cancel") : null
      if (stage === "prompt") assert.equal((await f.open().call("start")).error, "speech/busy")
      wait.resolve(stage === "check" ? -1 : yes)
      await setImmediate()
      if (cancelled) assert.deepEqual(await cancelled, ok)
      if (end !== "close") assert.deepEqual(await starting, interrupted)
      else assert.equal(current.pending.size, 1)
      assert.equal(f.counters.starts, stage === "start" ? 1 : 0)
      assert.equal(f.counters.releases, stage === "start" || stage === "open" ? 1 : 0)
      assert.equal(f.counters.prompts, stage === "prompt" ? 1 : 0)
      assert.equal(f.listeners.size, 0)
    }
  }
})

test("stop drops empty and short clips, and only admits the original recorder's bounded PCM", async () => {
  const f = setup()
  f.show()
  const { call } = f.open()
  for (const bytes of [0, 9598]) {
    assert.deepEqual(await call("start"), ok)
    if (bytes) f.silence(bytes)
    assert.deepEqual(await call("stop"), { error: "speech/invalid-audio", length: 0 })
    assert.deepEqual(await call("take"), interrupted)
  }
  assert.deepEqual(await call("start"), ok)
  f.silence(32002)
  await setImmediate()
  assert.equal(f.counters.releases, 3)
  assert.deepEqual(await call("stop"), { error: "", length: 32044 })
  assert.deepEqual(await call("cancel"), ok)
  assert.deepEqual(await call("take"), interrupted)
  assert.equal(f.counters.encodes, 0)
})

test("background or page retirement discards active PCM, stopped WAV and in-flight encodings", async () => {
  for (const stage of ["active", "stopping", "stopped", "encoding"]) {
    for (const end of ["hide", "close"]) {
      const gate = Promise.withResolvers()
      const f = setup({
        release: () => stage === "stopping" ? gate.promise : undefined,
        encode: () => stage === "encoding" ? gate.promise : undefined,
      })
      f.show()
      const { call, channel, pending } = f.open()
      assert.deepEqual(await call("start"), ok)
      f.silence(9600)
      let waiting
      if (stage === "stopping") waiting = call("stop")
      if (stage === "stopped" || stage === "encoding") {
        assert.deepEqual(await call("stop"), { error: "", length: 9644 })
        if (stage === "encoding") waiting = call("take")
      }
      await setImmediate()
      if (end === "close") channel.close()
      else { f.hide(); f.show() }
      gate.resolve()
      await setImmediate()
      assert.equal(f.counters.releases, 1)
      assert.equal(f.listeners.size, 0)
      if (end === "close") assert.equal(pending.size, waiting ? 1 : 0)
      else {
        if (waiting) assert.deepEqual(await waiting, interrupted)
        assert.deepEqual(await call("stop"), interrupted)
        assert.deepEqual(await call("take"), interrupted)
      }
      const next = f.open()
      assert.deepEqual(await next.call("take"), interrupted)
      assert.deepEqual(await next.call("start"), ok)
      assert.deepEqual(await next.call("cancel"), ok)
    }
  }
})

test("interruptions, dropped frames and unreleased hardware never expose a recording", async () => {
  for (const reason of ["interrupt", "overflow", "release"]) {
    const f = setup({
      overflow: reason === "overflow" ? 1 : 0,
      release: n => { if (reason === "release" && n <= 2) throw new Error("private capturer details") },
    })
    f.show()
    const { call } = f.open()
    assert.deepEqual(await call("start"), ok)
    f.silence(9600)
    if (reason === "interrupt") f.listeners.get("audioInterrupt")({ hintType: 2 })
    await setImmediate()
    if (reason === "release") {
      assert.deepEqual(await call("cancel"), interrupted)
      assert.equal((await call("start")).error, "speech/busy")
      assert.equal(f.counters.starts, 1)
      assert.deepEqual(await call("start"), ok)
      assert.deepEqual(await call("cancel"), ok)
    }
    assert.deepEqual(await call("stop"), interrupted)
    assert.deepEqual(await call("take"), interrupted)
    assert.equal(f.counters.encodes, 0)
  }
})
