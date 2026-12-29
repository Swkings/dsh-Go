// @vitest-environment jsdom
import { afterEach, expect, it, vi } from "vitest"
import { backgroundCall } from "./voiceBackground"

afterEach(() => vi.unstubAllGlobals())

function native() {
  const run = new AbortController()
  const bridge = { postMessage: vi.fn(), onmessage: null as ((event: MessageEvent<string>) => void) | null }
  vi.stubGlobal("dshVoiceBackground", bridge)
  const speaking = vi.fn()
  const complete = vi.fn()
  const mute = vi.fn()
  const stop = vi.fn(() => run.abort())
  const call = backgroundCall(run.signal, 12, 700, speaking, complete, mute, stop)
  const id = bridge.postMessage.mock.calls[0][0].split(":")[1]
  const emit = (op: string, rest = "") =>
    bridge.onmessage?.(new MessageEvent("message", { data: op + ":" + id + rest }))
  const block = (sample: number, serial = 1) =>
    emit("pcm", ":" + serial + ":" + btoa(String.fromCharCode(0, sample).repeat(1600)))
  return { run, bridge, call, emit, block, speaking, complete, mute, stop, id }
}

it("receives 16 kHz signed PCM in 20 ms frames and ends a turn on silence", async () => {
  const { run, call, emit, block, complete, speaking, bridge, id } = native()
  emit("ready")
  const capture = await call
  capture.enable(true)
  complete.mockImplementation(() => capture.enable(false))
  block(192)
  expect(bridge.postMessage).toHaveBeenLastCalledWith("ack:" + id + ":1")
  block(64)
  expect(speaking).toHaveBeenCalledOnce()
  for (let i = 0; i < 7; i++) block(0)
  expect(complete).toHaveBeenCalledOnce()
  const samples = complete.mock.calls[0][0]
  expect(samples).toHaveLength(45)
  expect(samples[0]).toHaveLength(320)
  expect(samples[0][0]).toBe(-0.5)
  expect(samples[5][0]).toBe(0.5)
  expect(bridge.postMessage).toHaveBeenLastCalledWith("idle:" + id + ":2")
  block(64)
  run.abort()
  expect(bridge.postMessage).toHaveBeenLastCalledWith("stop:" + id)
  expect(bridge.onmessage).toBeNull()
})

it("drops retired intervals and muted speech before restarting capture", async () => {
  const { run, call, emit, block, speaking, bridge, id, mute, stop } = native()
  emit("ready")
  const capture = await call
  capture.enable(true)
  block(32)
  capture.mute(true)
  expect(bridge.postMessage).toHaveBeenLastCalledWith("mute:" + id)
  emit("unmuted")
  expect(mute).not.toHaveBeenCalled()
  emit("muted")
  expect(mute).toHaveBeenCalledWith(true)
  capture.enable(false)
  emit("unmuted")
  capture.enable(true)
  block(32)
  block(32, 3)
  expect(speaking).not.toHaveBeenCalled()
  expect(bridge.postMessage).toHaveBeenLastCalledWith("ack:" + id + ":3")
  emit("check")
  expect(bridge.postMessage).toHaveBeenLastCalledWith("alive:" + id)
  emit("pcm", ":3:AAAA")
  expect(run.signal.aborted).toBe(true)
  expect(stop).toHaveBeenCalledOnce()
})

it("does not start a replacement call from a stale grant or cancel", async () => {
  const a = native()
  a.run.abort()
  await expect(a.call).rejects.toThrow()
  const b = native()
  for (const op of ["ready", "cancel", "muted"])
    b.bridge.onmessage!(new MessageEvent("message", { data: op + ":" + a.id }))
  b.emit("denied")
  await expect(b.call).rejects.toThrow("speech/background-unavailable")
  expect(b.mute).not.toHaveBeenCalled()
  expect(b.stop).not.toHaveBeenCalled()
  b.run.abort()
})
