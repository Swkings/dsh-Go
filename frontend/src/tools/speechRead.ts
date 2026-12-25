import { Play, Square, Volume2 } from "lucide"
import { SpeechVoices } from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import { tr, translatedLabels } from "../i18n"
import { maskSecrets } from "../privacy"
import { button, el, errorText, icon, iconButton, modal, notify, setIconTitle } from "../ui"
import { speechError } from "./speechInput"
import { playSpeech } from "./speechPlayer"
import { speechPieces } from "./speechText"

const labels = translatedLabels({ stella: "海星（女声）", tide: "暗潮（男声）" })
const errors = translatedLabels({
  "speech/target-changed": "主机或朗读服务已更换，请重新确认。",
  "speech/unavailable": "当前主机暂不支持朗读。",
  "speech/too-large": "朗读内容超过服务限制。",
  "speech/invalid-audio": "无法播放朗读音频。",
  "speech/interrupted": "朗读失败",
})
const preference = "dsh-go.read-aloud.voice"

export function readingError(error: unknown) {
  const code = errorText(error)
  if (errors[code]) return errors[code]
  if (code.startsWith("speech/") || code === "dsh/disconnected") return speechError(error)
  return tr("无法播放朗读音频。")
}

export function voiceSelector(voices: string[]) {
  const voice = el("select")
  for (const id of voices) voice.add(new Option(labels[id] || id, id))
  const selected = localStorage.getItem(preference) || "stella"
  if (voices.includes(selected)) voice.value = selected
  const label = el("label", "", tr("朗读的声音"))
  label.append(voice)
  return { label, voice, save: () => localStorage.setItem(preference, voice.value) }
}

export class ReadAloud {
  readonly root = el("div", "read-player")
  private current?: AbortController
  constructor() {
    this.root.hidden = true
  }

  stop() {
    this.current?.abort()
  }

  button(text: string) {
    const trigger = iconButton(tr("朗读"), Volume2)
    trigger.classList.add("read-aloud")
    trigger.onclick = () => {
      const same = trigger.classList.contains("reading")
      this.stop()
      if (same) return
      const pieces = speechPieces(text)
      if (!pieces.length) return notify(tr("这条回复没有可以朗读的文字"))
      const run = (this.current = new AbortController())
      trigger.classList.add("reading")
      trigger.replaceChildren(icon(Square))
      setIconTitle(trigger, tr("停止朗读"))
      run.signal.addEventListener(
        "abort",
        () => {
          this.current = undefined
          trigger.classList.remove("reading")
          trigger.replaceChildren(icon(Volume2))
          setIconTitle(trigger, tr("朗读"))
        },
        { once: true },
      )
      window.addEventListener("pagehide", () => run.abort(), { signal: run.signal })
      document.addEventListener(
        "visibilitychange",
        () => {
          if (document.hidden) run.abort()
        },
        { signal: run.signal },
      )
      void confirmReading(this.root, pieces, run)
    }
    return trigger
  }
}

async function confirmReading(root: HTMLElement, pieces: string[], run: AbortController) {
  const { signal } = run
  const dialog = modal(tr("朗读"))
  dialog.classList.add("read-dialog")
  const status = el("p", "muted", tr("正在读取主机语音服务…"))
  status.setAttribute("role", "status")
  dialog.append(status)
  dialog.onclose = dialog.oncancel = () => run.abort()
  dialog.querySelector<HTMLButtonElement>("header button")!.onclick = () => run.abort()
  const dismiss = () => {
    dialog.onclose = dialog.oncancel = null
    if (dialog.open) dialog.close()
    dialog.remove()
  }
  signal.addEventListener("abort", dismiss, { once: true })
  dialog.showModal()
  try {
    const request = SpeechVoices()
    const cancel = () => void request.cancel()
    signal.addEventListener("abort", cancel, { once: true })
    const target = await request.finally(() => signal.removeEventListener("abort", cancel))
    if (signal.aborted) return
    if (!target.voices?.length || !["account", "api-key"].includes(target.target)) {
      status.textContent =
        target.target === "sign-in-required" ? tr("请先在主机登录 DeepSeek。") : tr("当前主机暂不支持朗读。")
      return
    }
    status.textContent =
      target.target === "account"
        ? tr(
            "确认后，主机 {0} 将使用其 DeepSeek 账号，分段发送下方文字给 DeepSeek 朗读，可能产生费用。",
            maskSecrets(target.host),
          )
        : tr(
            "确认后，主机 {0} 将使用其 API 密钥，分段发送下方文字给 DeepSeek 朗读，可能产生费用。",
            maskSecrets(target.host),
          )
    const { label, voice, save } = voiceSelector(target.voices)
    const preview = el("div", "read-preview", pieces.join("\n"))
    preview.tabIndex = 0
    const actions = el("div", "actions")
    const back = button(tr("取消"))
    back.onclick = () => run.abort()
    const play = button(tr("确认并朗读"), Play, "primary")
    actions.append(back, play)
    dialog.append(label, preview, actions)
    const failed = (error: unknown) => {
      if (signal.aborted) return
      run.abort()
      notify(readingError(error))
    }
    play.onclick = () => {
      if (!dialog.open || signal.aborted) return
      signal.removeEventListener("abort", dismiss)
      dismiss()
      try {
        save()
        playSpeech(root, pieces, target.generation, voice.value, run, failed)
      } catch (error) {
        failed(error)
      }
    }
  } catch (error) {
    if (!signal.aborted) {
      status.className = "problem"
      status.textContent = readingError(error)
    }
  }
}
