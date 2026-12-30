import { Events } from "@wailsio/runtime"
import { SpeechDictation, SpeechSystemGeneration } from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import { tr } from "../i18n"
import { requestID } from "../requestID"
import { button, el, modal } from "../ui"
import { systemLanguage } from "./speechSystem"

export function openDictation(
  insert: (text: string) => void,
  hostInput: () => () => void,
  describe: (error: unknown) => string,
) {
  const dialog = modal(tr("iOS 听写"))
  dialog.classList.add("read-dialog")
  const { label, select } = systemLanguage()
  const route = el("p", "muted")
  const status = el("p", "muted")
  status.setAttribute("role", "status")
  const transcript = el("textarea")
  transcript.rows = 4
  transcript.hidden = true
  transcript.setAttribute("aria-label", tr("识别结果"))
  const actions = el("div", "actions")
  const host = button(tr("改用主机识别…"))
  const cancel = button(tr("取消"))
  const lifetime = new AbortController()
  const { signal } = lifetime
  let pending: ReturnType<typeof SpeechDictation> | undefined
  let closeHost: (() => void) | undefined
  let off: (() => void) | undefined
  const close = () => {
    if (signal.aborted) return
    lifetime.abort()
    off?.()
    off = undefined
    if (pending) void pending.cancel()
    if (dialog.open) dialog.close()
    dialog.remove()
  }
  cancel.onclick = close
  host.onclick = () => {
    if (!dialog.open || select.disabled || signal.aborted) return
    close()
    closeHost = hostInput()
  }
  dialog.onclose = dialog.oncancel = close
  dialog.querySelector("header button")!.addEventListener("click", close)
  window.addEventListener("pagehide", close, { signal })
  document.addEventListener("visibilitychange", () => document.hidden && close(), { signal })
  const body = el("div", "tool-list")
  body.append(label, route, transcript, status, actions)
  dialog.append(body)
  dialog.showModal()

  const generation = SpeechSystemGeneration()
  let selected = ""
  function failure(error: unknown) {
    if (signal.aborted) return
    selected = ""
    select.disabled = false
    transcript.hidden = true
    transcript.value = ""
    status.className = "problem"
    status.textContent = describe(error)
    const retry = button(tr("重试"))
    retry.onclick = probe
    actions.replaceChildren(cancel, host, retry)
  }

  async function probe() {
    const id = (selected = requestID())
    const language = select.value
    route.textContent = ""
    status.className = "muted"
    status.textContent = tr("正在检查")
    actions.replaceChildren(cancel, host)
    if (pending) void pending.cancel()
    try {
      const owner = await generation
      if (id !== selected || signal.aborted) return
      const target = await (pending = SpeechDictation(owner, id, "probe", language))
      if (id !== selected || signal.aborted) return
      if (target !== "device" && target !== "apple") throw new Error("speech/dictation-unavailable")
      const local = target === "device"
      route.textContent = local
        ? tr("使用本机听写，音频不会上传。")
        : tr("此语言需要 Apple 语音服务。确认后，听写时的音频会发送给 Apple。")
      status.textContent = tr(" 识别结果不会自动发送。")
      const start = button(local ? tr("开始本机听写") : tr("同意并开始 Apple 听写"), undefined, "primary")
      start.onclick = () => {
        if (id === selected && dialog.open && !document.hidden && !select.disabled)
          void listen(owner, id, language, target)
      }
      actions.append(start)
    } catch (error) {
      if (id === selected) failure(error)
    } finally {
      if (id === selected) pending = undefined
    }
  }

  async function listen(owner: string, id: string, language: string, target: string) {
    select.disabled = true
    transcript.hidden = false
    transcript.readOnly = true
    status.textContent = tr("等待授权")
    const stop = button(tr("停止"), undefined, "primary")
    stop.disabled = true
    actions.replaceChildren(cancel, stop)
    let finishing = false
    let finishFailure: unknown
    off = Events.On("dictation:" + id, ({ data }) => {
      if (signal.aborted || id !== selected || !pending) return
      transcript.value = data
      if (!finishing) {
        stop.disabled = false
        status.textContent = tr("正在听，请讲话")
      }
    })
    stop.onclick = async () => {
      finishing = stop.disabled = true
      status.textContent = tr("正在识别…")
      try {
        await SpeechDictation(owner, id, "finish", language)
      } catch (error) {
        if (!signal.aborted && pending && id === selected) {
          finishFailure = error
          void pending.cancel()
        }
      }
    }
    try {
      const text = await (pending = SpeechDictation(owner, id, target, language))
      if (signal.aborted || document.hidden) return close()
      if (!text.trim()) {
        failure(new Error("speech/no-speech"))
        return
      }
      transcript.value = text
      transcript.readOnly = false
      status.textContent = tr(" 识别结果不会自动发送。")
      const add = button(tr("加入草稿"), undefined, "primary")
      transcript.oninput = () => (add.disabled = !transcript.value.trim())
      add.onclick = async () => {
        add.disabled = transcript.readOnly = true
        try {
          const active = await SpeechSystemGeneration()
          if (signal.aborted || document.hidden || !dialog.open) return
          if (active !== owner) throw new Error("speech/target-changed")
          close()
          insert(transcript.value)
        } catch (error) {
          failure(error)
        }
      }
      actions.replaceChildren(cancel, add)
    } catch (error) {
      failure(finishFailure ?? error)
    } finally {
      pending = undefined
      off?.()
      off = undefined
    }
  }
  select.onchange = probe
  void probe()
  return () => {
    close()
    closeHost?.()
  }
}
