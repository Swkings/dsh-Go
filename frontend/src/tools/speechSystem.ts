import { AudioLines, Square } from "lucide"
import { SpeechReadSystem } from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import { languages, locale, tr } from "../i18n"
import { el, icon, iconButton } from "../ui"

const tags = { zh: "zh-CN", en: "en-US", ja: "ja-JP", es: "es-ES", ko: "ko-KR", ru: "ru-RU" }

export function systemLanguage() {
  const select = el("select")
  for (const key of Object.keys(tags) as (keyof typeof tags)[]) {
    select.add(new Option(languages[key], tags[key]))
  }
  select.value = tags[locale()]
  const label = el("label", "", tr("语言"))
  label.append(select)
  return { label, select }
}

export async function playSystem(
  root: HTMLElement,
  pieces: string[],
  generation: string,
  language: string,
  run: AbortController,
) {
  const { signal } = run
  const status = el("span")
  status.setAttribute("role", "status")
  const stop = iconButton(tr("停止朗读"), Square)
  stop.onclick = () => run.abort()
  root.replaceChildren(icon(AudioLines), status, stop)
  root.hidden = false
  signal.addEventListener(
    "abort",
    () => {
      root.hidden = true
      root.replaceChildren()
    },
    { once: true },
  )
  for (const [index, piece] of pieces.entries()) {
    if (signal.aborted || document.hidden) return run.abort()
    status.textContent = tr("正在朗读") + " · " + (index + 1) + " / " + pieces.length
    const request = SpeechReadSystem(generation, language, piece)
    const cancel = () => void request.cancel()
    signal.addEventListener("abort", cancel, { once: true })
    try {
      await request
    } finally {
      signal.removeEventListener("abort", cancel)
    }
  }
  run.abort()
}
