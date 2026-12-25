import { AudioLines, Pause, Play, Square } from "lucide"
import { SpeechSynthesize } from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import { tr } from "../i18n"
import { el, icon, iconButton, setIconTitle } from "../ui"

export interface PlayingPiece {
  text: string
  duck: (on: boolean) => void
}

// DeepSeek returns signed little-endian PCM. Keep the service's 24 kHz
// sample rate on the buffer and let Web Audio resample for this device.
function decode(audio: AudioContext, raw: string) {
  const bytes = atob(raw)
  if (!bytes.length || bytes.length % 2) throw new Error("speech/invalid-audio")
  const buffer = audio.createBuffer(1, bytes.length / 2, 24000)
  const samples = buffer.getChannelData(0)
  for (let i = 0; i < samples.length; i++) {
    const value = bytes.charCodeAt(2 * i) | (bytes.charCodeAt(2 * i + 1) << 8)
    samples[i] = (value < 32768 ? value : value - 65536) / 32768
  }
  return buffer
}

export function playSpeech(
  root: HTMLElement,
  pieces: string[],
  generation: string,
  voice: string,
  run: AbortController,
  failed: (error: unknown) => void,
  output?: AudioContext,
  playing?: (piece?: PlayingPiece) => void,
) {
  const { signal } = run
  const audio = output ?? new AudioContext()
  const gain = playing ? audio.createGain() : undefined
  gain?.connect(audio.destination)
  const duck = (on: boolean) => gain?.gain.setTargetAtTime(on ? 0.25 : 1, audio.currentTime, 0.015)
  let current: AudioBufferSourceNode | undefined
  let pending: ReturnType<typeof SpeechSynthesize> | undefined
  let next: AudioBuffer | undefined
  let index = 0
  let paused = false
  const status = el("span")
  status.setAttribute("role", "status")
  const pause = iconButton(tr("暂停"), Pause)
  const stop = iconButton(tr("停止朗读"), Square)
  stop.onclick = () => run.abort()
  root.replaceChildren(icon(AudioLines), status, pause, stop)
  root.hidden = false

  function update() {
    pause.disabled = !current && !paused
    const state = paused ? tr("已暂停") : current ? tr("正在朗读") : tr("正在准备朗读…")
    status.textContent = state + " · " + (current ? index : index + 1) + " / " + pieces.length
  }

  signal.addEventListener(
    "abort",
    () => {
      if (pending) void pending.cancel()
      if (current) {
        current.onended = null
        current.stop()
        current.disconnect()
      }
      gain?.disconnect()
      if (!output) void audio.close()
      root.hidden = true
      root.replaceChildren()
    },
    { once: true },
  )

  pause.onclick = async () => {
    pause.disabled = true
    const resuming = paused
    try {
      if (resuming) await audio.resume()
      else {
        // A prefetched clip can arrive before the suspension completes.
        paused = true
        playing?.()
        await audio.suspend()
      }
      if (signal.aborted) return
      paused = !resuming
      setIconTitle(pause, paused ? tr("继续") : tr("暂停"))
      pause.replaceChildren(icon(paused ? Play : Pause))
      update()
      if (!paused) {
        if (current) playing?.({ text: pieces[index - 1], duck })
        advance()
      }
    } catch (e) {
      failed(e)
    }
  }

  // Fetch at most one piece ahead. Playback is ordered by the actual end
  // event, so a long reply does not allocate all its audio at once.
  function advance() {
    if (signal.aborted || paused) return
    try {
      if (!current && next) {
        const source = audio.createBufferSource()
        source.buffer = next
        source.connect(gain ?? audio.destination)
        source.onended = () => {
          if (signal.aborted) return
          source.disconnect()
          current = undefined
          advance()
        }
        source.start()
        current = source
        next = undefined
        index++
        playing?.({ text: pieces[index - 1], duck })
      }
      if (!current && index === pieces.length) return run.abort()
      update()
      if (!pending && !next && index < pieces.length) {
        pending = SpeechSynthesize(generation, voice, pieces[index])
        void pending
          .then(raw => {
            if (signal.aborted) return
            pending = undefined
            next = decode(audio, raw)
            advance()
          })
          .catch(error => {
            pending = undefined
            failed(error)
          })
      }
    } catch (e) {
      failed(e)
    }
  }
  update()
  // Unlock playback synchronously from the explicit confirmation gesture.
  void audio.resume().then(advance, failed)
}
