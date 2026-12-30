import { base64Audio, toWave } from "./speechMedia"

declare global {
  interface Window {
    dshVoiceScreen?: {
      postMessage(message: string): void
      onmessage: ((event: MessageEvent<string>) => void) | null
    }
  }
}

let callNumber = 0

// An Activity can pause while its document stays visible. Register only after
// getUserMedia succeeds so the permission dialog itself cannot end the call.
function watchAndroidCall(signal: AbortSignal, interrupted: () => void) {
  const bridge = window.dshVoiceScreen
  if (!bridge) return
  const call = ++callNumber
  const receive = (event: MessageEvent<string>) => {
    if (!signal.aborted && event.data === "cancel:" + call) interrupted()
  }
  const post = (op: "hold" | "release") => {
    try {
      bridge.postMessage(op + ":" + call)
    } catch {
      // The Activity may already have retired this document.
    }
  }
  bridge.onmessage = receive
  signal.addEventListener(
    "abort",
    () => {
      if (bridge.onmessage === receive) bridge.onmessage = null
      post("release")
    },
    { once: true },
  )
  bridge.postMessage("watch:" + call)
  return () => post("hold")
}

export type CaptureMode = boolean | "playback"

// Match Android SpeechGate: during playback let echo cancellation settle,
// freeze the rising noise floor and require a longer, louder onset.
export class Utterance {
  private floor = NaN
  private loud = 0
  private quiet = 0
  private frames: Float32Array[] = []
  private playback = false
  private settle = 0
  speaking = false

  constructor(
    private seconds: number,
    private pauseMs = 1000,
    private echoCancelled = true,
  ) {}

  reset(mode: CaptureMode) {
    this.playback = mode === "playback"
    // Playback stopped mid-utterance. Keep the entire start of the new turn.
    if (mode === true && this.speaking) return
    if (mode === true) this.floor = NaN
    this.settle = this.playback ? 20 : 0
    this.loud = this.quiet = 0
    this.speaking = false
    this.frames = []
  }

  push(frame: Float32Array, db: number) {
    if (Number.isNaN(this.floor)) this.floor = Math.min(-60, db)
    if (db < this.floor) this.floor += (db - this.floor) * 0.5
    else if (!this.speaking && !this.playback) this.floor += (db - this.floor) * 0.01
    if (this.settle > 0) {
      this.settle--
      return
    }
    const threshold = this.playback
      ? Math.max(-40, this.floor + (this.echoCancelled ? 24 : 30))
      : Math.max(-50, this.floor + 15)
    this.frames.push(frame)
    if (!this.speaking) {
      this.loud = db >= threshold ? this.loud + 1 : 0
      if (this.loud >= (this.playback ? 10 : 6)) this.speaking = true
      else if (this.frames.length > 15) this.frames.shift()
    } else {
      this.quiet = db < threshold - 6 ? this.quiet + 1 : 0
    }
    if (this.speaking && (this.quiet * 20 >= this.pauseMs || this.frames.length >= Math.floor(this.seconds * 50)))
      return this.frames.slice(0, Math.floor(this.seconds * 50))
  }
}

export async function wave(frames: Float32Array[], sampleRate: number, seconds: number) {
  const count = frames[0].length * frames.length
  // Native microphones already supply mono 16 kHz. A background WebView can
  // suspend its rendering context even while the native capture is active.
  if (sampleRate === 16000) {
    const samples = new Float32Array(count)
    frames.forEach((frame, i) => samples.set(frame, i * frame.length))
    return base64Audio(toWave({ length: count, sampleRate, numberOfChannels: 1, getChannelData: () => samples }, seconds))
  }
  const offline = new OfflineAudioContext(1, Math.floor((16000 * count) / sampleRate), 16000)
  const buffer = offline.createBuffer(1, count, sampleRate)
  const samples = buffer.getChannelData(0)
  frames.forEach((frame, i) => samples.set(frame, i * frame.length))
  const source = offline.createBufferSource()
  source.buffer = buffer
  source.connect(offline.destination)
  source.start()
  return base64Audio(toWave(await offline.startRendering(), seconds))
}

export async function microphone(
  audio: AudioContext,
  seconds: number,
  signal: AbortSignal,
  speaking: () => void,
  utterance: (frames: Float32Array[]) => void,
  interrupted: () => void,
  pauseMs: number,
) {
  const stream = await navigator.mediaDevices.getUserMedia({
    audio: { channelCount: 1, echoCancellation: true, noiseSuppression: true },
    video: false,
  })
  const tracks = stream.getTracks()
  const release = () => tracks.forEach(track => track.stop())
  if (signal.aborted) {
    release()
    signal.throwIfAborted()
  }
  signal.addEventListener("abort", release, { once: true })
  for (const track of tracks) {
    track.enabled = false
    track.addEventListener("ended", interrupted, { signal })
  }
  const source = audio.createMediaStreamSource(stream)
  // Local WebViews do not all support loading AudioWorklet modules.
  // Only read the input. The connected output remains silent.
  const tap = audio.createScriptProcessor(1024, 1, 1)
  const size = Math.round(audio.sampleRate / 50)
  const echoCancelled = tracks[0].getSettings?.().echoCancellation === true
  const gate = new Utterance(Math.min(seconds, 110), pauseMs, echoCancelled)
  let hold = watchAndroidCall(signal, interrupted)
  let enabled = false
  let frame = new Float32Array(size)
  let offset = 0
  tap.onaudioprocess = event => {
    if (!enabled || signal.aborted) return
    const input = event.inputBuffer.getChannelData(0)
    // Android keeps the screen on for a live call, never for a permission
    // prompt or a recorder that has yet to deliver any audio.
    if (
      hold &&
      input.length &&
      !document.hidden &&
      audio.state === "running" &&
      tracks.some(track => track.kind === "audio" && track.readyState === "live" && track.enabled && !track.muted)
    ) {
      hold()
      hold = undefined
    }
    for (const sample of input) {
      frame[offset++] = sample
      if (offset < size) continue
      let sum = 0
      for (const value of frame) sum += value * value
      const db = Math.max(-100, 10 * Math.log10(sum / size))
      const active = gate.speaking
      const done = gate.push(frame, db)
      frame = new Float32Array(size)
      offset = 0
      if (!active && gate.speaking) speaking()
      if (done) return utterance(done)
    }
  }
  signal.addEventListener(
    "abort",
    () => {
      tap.onaudioprocess = null
      source.disconnect()
      tap.disconnect()
      enabled = false
      gate.reset(false)
    },
    { once: true },
  )
  source.connect(tap)
  tap.connect(audio.destination)
  return (mode: CaptureMode) => {
    if (signal.aborted) return
    enabled = !!mode
    for (const track of tracks) track.enabled = enabled
    const continuing = mode === true && gate.speaking
    gate.reset(mode)
    if (continuing) return
    offset = 0
    frame.fill(0)
  }
}
