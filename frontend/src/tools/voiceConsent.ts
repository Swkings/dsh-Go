import { Phone } from "lucide"
import { SpeechCatalog, SpeechVoices } from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import { locale, tr } from "../i18n"
import { api } from "../api"
import { maskSecrets } from "../privacy"
import { button, el, modal } from "../ui"
import { routes, speechError, type Route } from "./speechInput"
import { voiceSelector } from "./speechRead"

export interface CallTarget {
  generation: string
  route: Route
  output: string
  voice: string
  pauseMs: number
  bargeIn: boolean
  background: boolean
}

export function duringCall<T>(request: Promise<T> & { cancel(): unknown }, signal: AbortSignal) {
  const cancel = () => void request.cancel()
  signal.addEventListener("abort", cancel, { once: true })
  return request.finally(() => signal.removeEventListener("abort", cancel))
}

export async function confirmCall(
  session: string,
  workspaceLabel: string | undefined,
  run: AbortController,
  start: (target: CallTarget) => void,
) {
  const { signal } = run
  const dialog = modal(tr("语音通话"))
  dialog.classList.add("read-dialog", "call-dialog")
  const notice = el("p", "muted", tr("正在读取主机语音服务…"))
  notice.setAttribute("role", "status")
  dialog.append(notice)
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
    const [input, output] = await Promise.all([
      duringCall(SpeechCatalog(), signal),
      duringCall(SpeechVoices(), signal),
    ])
    if (signal.aborted) return
    if (output.generation !== input.generation + "/" + output.target || output.host !== input.host)
      throw new Error("speech/target-changed")
    if (!output.voices?.length || !["account", "api-key"].includes(output.target)) {
      notice.textContent =
        output.target === "sign-in-required" ? tr("请先在主机登录 DeepSeek。") : tr("当前主机暂不支持朗读。")
      return
    }
    const options = routes(input).filter(route => route.seconds >= 0.3)
    if (!options.length) {
      notice.textContent = tr("当前主机没有就绪的识别服务，请先在语音设置中选择或准备模型。")
      return
    }
    const host = maskSecrets(input.host)
    notice.textContent = session
      ? tr("主机 {0} · 当前对话 {1}", host, maskSecrets(session))
      : tr("确认后将在主机 {0} 新建对话，不发送已有草稿。", host)
    if (workspaceLabel) notice.append(el("br"), tr("工作区") + " · " + maskSecrets(workspaceLabel))
    const label = el("label", "", tr("本次识别服务"))
    const provider = el("select")
    for (const route of options) provider.add(new Option(maskSecrets(route.label)))
    label.append(provider)
    const destination = el("p", "muted")
    function showRoute() {
      const route = options[provider.selectedIndex]
      destination.textContent =
        route.location === "host-local"
          ? tr("确认后，音频将交给主机 {0} 上的 {1} 识别。", host, maskSecrets(route.label))
          : tr("确认后，主机 {0} 会将音频转交给 {1} 云服务，可能产生费用。", host, maskSecrets(route.label))
    }
    provider.onchange = showRoute
    showRoute()
    const reading = voiceSelector(output.voices)
    const duration = el("label", "", tr("停顿多久后发送"))
    const pause = el("select")
    const seconds = new Intl.NumberFormat(locale(), { style: "unit", unit: "second" })
    for (const ms of [700, 1000, 1600]) pause.add(new Option(seconds.format(ms / 1000), String(ms)))
    pause.value = "1000"
    duration.append(pause)
    const interrupt = el("label")
    const bargeIn = el("input")
    bargeIn.type = "checkbox"
    interrupt.append(bargeIn, tr("允许在朗读时插话"))
    const background = el("input")
    background.type = "checkbox"
    const keep = el("label")
    keep.append(background, tr("本次通话切到后台或锁屏后继续"))
    const terms =
      output.target === "account"
        ? tr("主机将使用其 DeepSeek 账号，分段发送本次通话的回复正文给 DeepSeek 朗读，可能产生费用。")
        : tr("主机将使用其 API 密钥，分段发送本次通话的回复正文给 DeepSeek 朗读，可能产生费用。")
    const back = button(tr("取消"))
    back.onclick = () => run.abort()
    const agree = button(tr("同意并开始通话"), Phone, "primary")
    agree.onclick = () => {
      if (!dialog.open || signal.aborted) return
      reading.save()
      signal.removeEventListener("abort", dismiss)
      dismiss()
      start({
        generation: input.generation,
        route: options[provider.selectedIndex],
        output: output.generation,
        voice: reading.voice.value,
        pauseMs: Number(pause.value),
        bargeIn: bargeIn.checked,
        background: background.checked,
      })
    }
    const actions = el("div", "actions")
    actions.append(back, agree)
    dialog.append(
      el(
        "p",
        "",
        tr("本次通话会持续使用麦克风。你停顿后，识别的文字会自动发送到当前对话。其他人的声音也可能被发送。"),
      ),
      label,
      destination,
      reading.label,
      duration,
      interrupt,
      el("p", "muted", tr("开启后，朗读时也会收音并识别。说“停”可停止朗读。扬声器回声可能被误发，建议佩戴耳机。")),
      ...(window.dshVoiceBackground || api.callPlatform
        ? [
            keep,
            el(
              "p",
              "muted",
              api.callPlatform
                ? tr("允许后，切到后台或锁屏时仍会收音、自动发送和朗读。静音期间不处理或传输声音。请返回应用挂断。")
                : tr("允许后，即使离开应用也会继续收音、自动发送和朗读。需要麦克风与通知权限，可在通知中静音或挂断。"),
            ),
          ]
        : []),
      el("p", "muted", terms),
      el("p", "", tr("静音会丢弃未发送的录音。挂断不会取消主机已收到的任务。")),
      actions,
    )
  } catch (e) {
    if (signal.aborted) return
    notice.className = "problem"
    notice.textContent = speechError(e)
  }
}
