import { Utterance, type CaptureMode } from "./voiceCapture"

export interface CallBridge {
  postMessage(message: string): void
  onmessage: ((event: MessageEvent<string>) => void) | null
  id?: string
}

declare global {
  interface Window {
    dshVoiceBackground?: CallBridge
  }
}

let nextCall = 0

export function backgroundCall(
  signal: AbortSignal,
  seconds: number,
  pauseMs: number,
  speaking: () => void,
  utterance: (frames: Float32Array[]) => void,
  setMuted: (muted: boolean) => void,
  interrupted: () => void,
  bridge = window.dshVoiceBackground,
  background = true,
) {
  return new Promise<{
    enable(mode: CaptureMode): void
    mute(value: boolean): void
    confirm(signal: AbortSignal): Promise<void>
  }>((resolve, reject) => {
    if (!bridge) throw new Error("speech/background-unavailable")
    const call = bridge.id ?? String(++nextCall)
    const gate = new Utterance(Math.min(seconds, 110), pauseMs, false)
    let ready = false
    let listening = false
    let serial = 0
    let pendingMute: boolean | undefined
    let confirmed: (() => void) | undefined

    function fail(reason: string) {
      if (ready) interrupted()
      else reject(new Error(reason))
    }

    function post(op: string, block = false) {
      try {
        bridge!.postMessage(op + ":" + call + (block ? ":" + serial : ""))
      } catch {
        fail("speech/interrupted")
      }
    }

    // The Android notification can mute before its event reaches this
    // document. Check the same interval before uploading and again before sending.
    function confirm(processing: AbortSignal) {
      return new Promise<void>((done, reject) => {
        const cancelled = () => {
          confirmed = undefined
          reject(processing.reason)
        }
        confirmed = () => {
          processing.removeEventListener("abort", cancelled)
          confirmed = undefined
          done()
        }
        processing.addEventListener("abort", cancelled, { once: true })
        post("confirm", true)
      })
    }

    function enable(mode: CaptureMode) {
      if (signal.aborted) return
      gate.reset(mode)
      if (listening === !!mode) return
      listening = !!mode
      serial++
      post(listening ? "listen" : "idle", true)
    }

    // Each message contains five 20 ms PCM16 frames. Apply the same speech
    // detector as Web Audio. Never include the muted tail in the next interval.
    function consume(data: string) {
      const bytes = atob(data)
      if (bytes.length !== 3200) throw new Error("speech/invalid-audio")
      for (let offset = 0; offset < bytes.length; offset += 640) {
        const frame = new Float32Array(320)
        let power = 0
        for (let i = 0; i < frame.length; i++) {
          const low = bytes.charCodeAt(offset + i * 2)
          const high = bytes.charCodeAt(offset + i * 2 + 1)
          const sample = ((high << 24) | (low << 16)) / 2147483648
          frame[i] = sample
          power += sample * sample
        }
        const active = gate.speaking
        const done = gate.push(frame, Math.max(-100, 10 * Math.log10(power / frame.length)))
        if (!active && gate.speaking) speaking()
        if (done) return utterance(done)
      }
    }

    function receive(event: MessageEvent<string>) {
      if (signal.aborted) return
      const [op, owner, block, data] = event.data.split(":")
      if (owner !== call) return
      if (op === "cancel" || op === "denied")
        return fail(bridge === window.dshVoiceBackground ? "speech/background-unavailable" : "speech/call-unavailable")
      if (op === "ready") {
        ready = true
        resolve({
          enable,
          confirm,
          mute(value) {
            pendingMute = value
            post(value ? "mute" : "unmute")
          },
        })
        return
      }
      if (!ready) return
      if (op === "check") return post("alive")
      if (op === "confirmed" && block === String(serial)) return confirmed?.()
      if (op === "muted" || op === "unmuted") {
        const muted = op === "muted"
        if (pendingMute !== undefined && muted !== pendingMute) return
        pendingMute = undefined
        return setMuted(muted)
      }
      if (op !== "pcm" || block !== String(serial) || !listening) return
      try {
        consume(data)
        if (listening && !signal.aborted && block === String(serial)) post("ack", true)
      } catch {
        interrupted()
      }
    }

    bridge.onmessage = receive
    signal.addEventListener(
      "abort",
      () => {
        if (bridge.onmessage === receive) bridge.onmessage = null
        gate.reset(false)
        post("stop")
        if (!ready) reject(signal.reason)
      },
      { once: true },
    )
    post(background ? "start" : "foreground")
  })
}
