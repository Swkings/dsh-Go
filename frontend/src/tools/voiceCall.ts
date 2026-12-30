import { Mic, MicOff, Phone, PhoneOff } from "lucide"
import {
  SpeechCreate,
  SpeechSend,
  SpeechTranscribe,
} from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import { api, type ChatEvent } from "../api"
import { requestID } from "../requestID"
import { tr } from "../i18n"
import { el, errorText, icon, iconButton, notify, setIconTitle } from "../ui"
import { speechError } from "./speechInput"
import { playSpeech, type PlayingPiece } from "./speechPlayer"
import { readingError } from "./speechRead"
import { speechPieces } from "./speechText"
import { microphone, wave, type CaptureMode } from "./voiceCapture"
import { confirmCall, duringCall, type CallTarget } from "./voiceConsent"
import { backgroundCall } from "./voiceBackground"
import { nativeAudio } from "./voiceNative"
import { overWords } from "./voiceOverlap"

type Turn = { request: string; echoed: boolean; sent: boolean; finished: boolean; replies: string[] }

function changed() {
  return tr("通话已结束。对话状态发生变化，请核对消息后再试。")
}

function uncertain() {
  return tr("未能确认语音消息的投递结果，请检查对话，避免重复发送。")
}

export class VoiceCall {
  readonly root = el("section", "voice-call")
  private status = el("span", "", tr("正在连接…"))
  private mute = iconButton(tr("静音"), Mic)
  private hangup = iconButton(tr("挂断"), PhoneOff)
  private player = el("div", "read-player")
  private run = new AbortController()
  private audio?: AudioContext
  private target!: CallTarget
  private enable?: (mode: CaptureMode) => void
  private nativeCapture?: Awaited<ReturnType<typeof backgroundCall>>
  private muted = false
  private processing?: AbortController
  private reading?: AbortController
  private clip?: PlayingPiece
  private overlap?: { timer: number; text: string }
  private turn?: Turn
  private timeout?: number

  constructor(
    private id: string,
    private scope: string,
    private openNew: (id: string) => void,
    finished: () => void,
  ) {
    const bar = el("div", "read-player")
    this.hangup.classList.add("danger")
    this.hangup.onclick = () => this.stop()
    this.status.setAttribute("role", "status")
    this.mute.disabled = true
    this.mute.onclick = () => {
      const muted = !this.muted
      if (!this.nativeCapture) return this.setMuted(muted)
      // Discard an in-flight recognition immediately. Only an acknowledgement
      // from the microphone owner can resume capture.
      this.mute.disabled = true
      if (muted) this.setMuted(true)
      this.nativeCapture.mute(muted)
    }
    bar.append(icon(Phone), this.status, this.mute, this.hangup)
    this.player.hidden = this.root.hidden = true
    this.root.append(bar, this.player)
    const { signal } = this.run
    signal.addEventListener(
      "abort",
      () => {
        clearTimeout(this.timeout)
        clearTimeout(this.overlap?.timer)
        this.processing?.abort()
        this.reading?.abort()
        if (this.audio) {
          this.audio.onstatechange = null
          void this.audio.close()
        }
        this.root.remove()
        finished()
      },
      { once: true },
    )
    window.addEventListener("pagehide", () => this.stop(), { signal })
    document.addEventListener("freeze", () => this.stop(), { signal })
    document.addEventListener(
      "visibilitychange",
      () => {
        if (document.hidden && !this.canContinueHidden()) this.stop()
      },
      { signal },
    )
  }

  private canContinueHidden() {
    return !!this.nativeCapture && this.target.background
  }

  confirm(workspace?: { id: string; label: string }) {
    void confirmCall(this.id, workspace?.label, this.run, target => {
      this.target = target
      this.root.hidden = false
      this.hangup.focus()
      void this.start(workspace?.id ?? "")
    })
  }

  stop(message?: string) {
    if (this.run.signal.aborted) return
    this.run.abort()
    if (message) notify(message)
  }

  private async start(workspaceID: string) {
    const { signal } = this.run
    try {
      if (document.hidden) return this.stop()
      const audio = (this.audio = new AudioContext())
      await audio.resume()
      if (signal.aborted) return
      if (this.id) return this.connect()
      const id = await duringCall(SpeechCreate(this.target.generation, workspaceID), signal)
      if (signal.aborted) return
      this.id = id
      this.status.textContent = tr("正在同步对话…")
      this.openNew(id)
      // Start capture only after this new session's first snapshot.
    } catch (error) {
      this.stop(speechError(error))
    }
  }

  private async connect() {
    const { signal } = this.run
    const interrupted = () => this.stop(speechError(new Error("speech/interrupted")))
    this.status.textContent = tr("等待麦克风授权…")
    try {
      const speaking = () => this.speaking()
      const utterance = (frames: Float32Array[]) => void this.transcribe(frames)
      const { route, pauseMs, background } = this.target
      if (background || api.callPlatform) {
        this.nativeCapture = await backgroundCall(
          signal,
          route.seconds,
          pauseMs,
          speaking,
          utterance,
          muted => {
            this.mute.disabled = false
            this.setMuted(muted)
          },
          interrupted,
          api.callPlatform ? nativeAudio(this.target.generation, signal, interrupted) : undefined,
          background,
        )
        this.enable = this.nativeCapture.enable
      } else {
        this.enable = await microphone(
          this.audio!,
          route.seconds,
          signal,
          speaking,
          utterance,
          interrupted,
          pauseMs,
        )
      }
      if (signal.aborted) return
      this.audio!.onstatechange = () => {
        // Background capture owns a native microphone independent of Web Audio output.
        if (!this.reading && this.canContinueHidden() && this.audio?.state === "suspended") return
        if ((!this.reading || this.clip) && this.audio?.state !== "running") interrupted()
      }
      this.mute.disabled = false
      this.listen()
    } catch (error) {
      this.stop(speechError(error))
    }
  }

  private setMuted(muted: boolean) {
    if (this.muted === muted) return
    this.muted = muted
    this.mute.replaceChildren(icon(this.muted ? MicOff : Mic))
    setIconTitle(this.mute, this.muted ? tr("取消静音") : tr("静音"))
    this.mute.setAttribute("aria-pressed", String(this.muted))
    if (this.turn || (this.reading && !this.target.bargeIn)) return
    this.discardInput()
    this.listen()
  }

  private discardInput() {
    this.processing?.abort()
    this.processing = undefined
    this.endOverlap()
  }

  private listen() {
    if (this.run.signal.aborted) return
    if (document.hidden && !this.canContinueHidden()) return this.stop()
    if (this.muted || (this.reading && !this.clip)) {
      this.enable!(false)
      this.status.textContent = this.muted ? tr("已静音") : tr("语音通话")
    } else {
      this.enable!(this.clip ? "playback" : true)
      this.status.textContent = this.clip ? tr("朗读中，可以插话") : tr("正在听，请讲话")
    }
  }

  private speaking() {
    if (this.muted || this.run.signal.aborted) return
    this.status.textContent = tr("正在收音…")
    if (!this.clip || !this.reading) return
    this.clip.duck(true)
    // As in CallPause, the extra trailing silence of a slower pause setting
    // must not turn a short acknowledgement into an interruption.
    const pause = this.target.pauseMs
    const delay = 1600 + (pause === 1600 ? 1000 : pause === 1000 ? 400 : 0)
    const run = this.reading
    this.overlap = { text: this.clip.text, timer: window.setTimeout(() => run.abort(), delay) }
  }

  private endOverlap() {
    if (!this.overlap) return
    clearTimeout(this.overlap.timer)
    this.overlap = undefined
    this.clip?.duck(false)
  }

  private playback(piece?: PlayingPiece) {
    if (!piece) this.discardInput()
    const changed = !!this.clip !== !!piece
    this.clip = piece
    if (this.overlap && piece && !this.processing) this.overlap.text += piece.text
    if (changed) this.listen()
  }

  private async transcribe(frames: Float32Array[]) {
    if (this.muted || this.run.signal.aborted || this.turn || this.processing) return
    const over = this.overlap
    if (this.reading && !over) return
    this.enable!(false)
    if (over) {
      clearTimeout(over.timer)
      if (frames.length * 20 < 350) {
        this.endOverlap()
        return this.listen()
      }
    }
    this.status.textContent = tr("正在识别…")
    const process = (this.processing = new AbortController())
    const { signal } = process
    const { generation, route } = this.target
    try {
      const data = await wave(frames, this.nativeCapture ? 16000 : this.audio!.sampleRate, route.seconds)
      if (this.nativeCapture && !signal.aborted) await this.nativeCapture.confirm(signal)
      if (signal.aborted) return
      const text = await duringCall(
        SpeechTranscribe(generation, route.provider, route.location, route.language, data),
        signal,
      )
      if (this.nativeCapture && !signal.aborted) await this.nativeCapture.confirm(signal)
      if (signal.aborted) return
      const words = over ? overWords(text, over.text) : "speech"
      if (over && words !== "continue") this.reading?.abort()
      this.processing = undefined
      this.endOverlap()
      if (words !== "speech" || !text.trim()) return this.listen()
      await this.send(text)
    } catch (error) {
      if (signal.aborted) return
      if (over && errorText(error) === "speech/transcription-failed") {
        this.processing = undefined
        this.endOverlap()
        return this.listen()
      }
      this.stop(speechError(error))
    }
  }

  private async send(text: string) {
    const { signal } = this.run
    const turn: Turn = { request: requestID(), sent: false, echoed: false, finished: false, replies: [] }
    this.turn = turn
    this.status.textContent = tr("等待主机响应…")
    this.timeout = window.setTimeout(() => this.stop(uncertain()), 90000)
    try {
      await duringCall(SpeechSend(this.target.generation, this.id, this.scope, text, turn.request), signal)
      if (signal.aborted) return
      turn.sent = true
      this.reply(turn)
    } catch {
      this.stop(uncertain())
    }
  }

  event(event: ChatEvent) {
    if (event.sessionId !== this.id) return
    const turn = this.turn
    switch (event.type) {
      case "approval":
      case "question":
        return this.stop(tr("通话已结束，请手动处理当前请求。"))
      case "error":
      case "disconnected":
        return this.stop(changed())
      case "reset":
        if (this.scope) this.stop(changed())
        return
      case "snapshot":
        if (this.scope || !event.scope || event.running || event.subagent) return this.stop(changed())
        this.scope = event.scope
        return void this.connect()
      case "append": {
        const message = event.message
        if (!turn || turn.finished || !message || message.role === "system") return this.stop(changed())
        if (message.role === "user") {
          // Text can be identical on two clients. Only the durable RPC echo
          // authorizes reading the assistant steps that follow this prompt.
          if (turn.echoed || message.requestId !== turn.request) return this.stop(changed())
          turn.echoed = true
          clearTimeout(this.timeout)
        } else if (!turn.echoed) return this.stop(changed())
        else if (message.role === "assistant" && message.text) turn.replies.push(message.text)
        return
      }
      case "status":
        if (!turn || turn.finished) return this.stop(changed())
        if (event.running) return
        if (!turn.echoed) return this.stop(uncertain())
        turn.finished = true
        return this.reply(turn)
    }
  }

  private reply(turn: Turn) {
    if (!turn.sent || !turn.finished) return
    this.turn = undefined
    const pieces = turn.replies.flatMap(speechPieces)
    if (!pieces.length) return this.listen()
    const run = (this.reading = new AbortController())
    this.status.textContent = tr("语音通话")
    const fail = (error: unknown) => {
      if (!run.signal.aborted) this.stop(readingError(error))
    }
    try {
      playSpeech(
        this.player,
        pieces,
        this.target.output,
        this.target.voice,
        run,
        fail,
        this.audio,
        this.target.bargeIn ? piece => this.playback(piece) : undefined,
      )
      run.signal.addEventListener(
        "abort",
        () => {
          if (this.run.signal.aborted) return
          this.reading = undefined
          this.clip = undefined
          if (this.overlap) {
            clearTimeout(this.overlap.timer)
            if (!this.processing) this.enable!(true)
            return
          }
          // Skipping a paused reply leaves the shared audio context suspended.
          void this.audio!.resume().then(
            () => this.listen(),
            error => this.stop(readingError(error)),
          )
        },
        { once: true },
      )
    } catch (error) {
      fail(error)
    }
  }
}
