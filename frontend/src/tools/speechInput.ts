import { System } from "@wailsio/runtime"
import { translatedLabels, tr } from "../i18n"
import type { SpeechTarget } from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/models"
import * as service from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import { button, copyButton, el, errorText, modal, notify } from "../ui"

import { base64Audio, canRecord, readWave, record } from "./speechMedia"
import { recordOnDevice } from "./speechRecording"
import { openDictation } from "./speechDictation"

type Clip = Uint8Array | Awaited<ReturnType<typeof recordOnDevice>>

const errors = translatedLabels({
  "dsh/disconnected": "请先连接主机。",
  "speech/unavailable": "识别服务尚未就绪，请在语音设置中检查。",
  "speech/request-failed": "主机语音服务请求失败，请检查连接和权限。",
  "speech/target-changed": "主机或识别服务已更换，请重新打开语音输入。",
  "speech/too-large": "音频超过主机的大小或时长限制。",
  "speech/invalid-audio": "请使用至少 0.3 秒的 16 kHz 单声道 PCM16 WAV 文件。",
  "speech/background-unavailable": "无法启动后台通话。请在系统设置中允许麦克风和通话通知，或取消后台选项后重试。",
  "speech/call-unavailable": "无法开启通话。请检查麦克风权限，或结束正在使用麦克风的任务。",
  "speech/interrupted": "录音已中断，音频已丢弃。",
  "speech/no-speech": "没有识别到文字。",
  "speech/dictation-unavailable": "当前语言的 iOS 听写不可用，请检查语音设置或选择其他语言。",
  "speech/dictation-denied": "未获语音识别授权，请检查 iOS 隐私设置。",
  "speech/dictation-failed": "iOS 听写失败，请重试。",
  "speech/permission-denied": "没有麦克风权限。请检查系统及应用授权，或选择音频文件。",
  "speech/unauthorized": "主机拒绝访问，请检查登录和语音服务权限。",
  "speech/no-credential": "主机未配置语音服务凭据。",
  "speech/sign-in-required": "请先在主机登录 DeepSeek。",
  "speech/insufficient-balance": "主机账户余额不足。",
  "speech/rate-limited": "语音服务请求过于频繁。",
  "speech/busy": "语音服务繁忙。",
  "speech/timeout": "语音服务请求超时。",
  "speech/transcription-failed": "识别失败，请检查主机上的服务状态。",
  "speech/rejected": "主机拒绝了本次语音请求。",
  "speech/upstream-unreachable": "主机无法连接语音服务。",
})

export function speechError(e: unknown) {
  if (e instanceof DOMException && (e.name === "NotAllowedError" || e.name === "SecurityError"))
    return tr("没有麦克风权限。请检查系统及应用授权，或选择音频文件。")
  return errors[errorText(e)] ?? tr("语音处理失败，请检查权限、设备和音频格式。")
}

export function usable(phase: string) {
  return ["ready", "standby", "waking"].includes(phase)
}

export interface Route {
  provider: string
  location: string
  language: string
  label: string
  seconds: number
}

export function routes(target: SpeechTarget) {
  const cat = target.catalog
  const current = cat?.providers?.find(p => p.id === cat.selection.providerId)
  const options: Route[] = []
  if (cat && current && usable(current.preparation.phase) && ["cloud", "host-local"].includes(current.location)) {
    const seconds = Math.min(600, cat.maxDurationSeconds, (cat.maxAudioBytes - 44) / 32000)
    options.push({
      provider: current.id,
      location: current.location,
      language: cat.selection.language,
      label: current.name,
      seconds,
    })
  }
  if (target.bridge === "ready") {
    options.push({
      provider: "deepseek",
      location: "bridge",
      language: "",
      label: tr("DeepSeek（主机代理）"),
      seconds: 118,
    })
  }
  return options
}

export function openSpeechInput(insert?: (text: string) => void): () => void {
  if (insert && import.meta.env.MODE !== "ohos" && System.IsIOS())
    return openDictation(insert, () => openHostInput(insert), speechError)
  return openHostInput(insert)
}

function openHostInput(insert?: (text: string) => void): () => void {
  const dialog = modal(insert ? tr("语音输入") : tr("测试语音识别"))
  const notice = el("p", "muted", tr("正在读取主机语音服务…"))
  notice.setAttribute("aria-live", "polite")
  const body = el("div", "tool-list")
  dialog.append(body, notice)
  let closed = false
  let stop: (() => void) | undefined
  let foreground: AbortController | undefined
  const close = () => {
    if (closed) return
    closed = true
    foreground?.abort()
    stop?.()
    if (dialog.open) dialog.close()
    dialog.remove()
  }
  dialog.onclose = close
  dialog.oncancel = close
  dialog.querySelector("header button")!.addEventListener("click", close)
  dialog.showModal()
  const catalog = service.SpeechCatalog()
  stop = () => {
    void catalog.cancel()
  }
  void catalog.then(
    target => {
      if (closed) return
      stop = undefined
      const options = routes(target)
      if (!options.length) {
        notice.textContent = tr("当前主机没有就绪的识别服务，请先在语音设置中选择或准备模型。")
        return
      }
      const choice = el("select")
      choice.setAttribute("aria-label", tr("本次识别服务"))
      choice.add(new Option(tr("请选择识别服务"), ""))
      for (const [i, route] of options.entries()) choice.add(new Option(route.label, String(i)))
      if (options[0].location !== "bridge") choice.value = "0"
      const destination = el("p", "muted")
      const controls = el("div", "tool-row")
      body.append(el("strong", "", target.host), choice, destination, controls)
      function reset(message = "") {
        foreground?.abort()
        foreground = undefined
        const route = options[Number.parseInt(choice.value, 10)]
        choice.disabled = false
        controls.replaceChildren()
        notice.textContent = message
        notice.className = message ? "problem" : "muted"
        destination.textContent = ""
        if (!route) return
        const { location, label, seconds } = route
        const recordingSeconds = Math.min(seconds, Math.max(1, Math.floor(seconds) - 1))
        destination.textContent =
          location === "host-local"
            ? tr("确认后，音频将交给主机 {0} 上的 {1} 识别。", target.host, label)
            : tr("确认后，主机 {0} 会将音频转交给 {1} 云服务，可能产生费用。", target.host, label)
        destination.append(el("span", "", tr(" 识别结果不会自动发送。")))
        if (seconds < 0.3) {
          notice.textContent = tr("主机允许的录音时长不足 0.3 秒。")
          return
        }
        const file = el("input")
        file.type = "file"
        file.accept = ".wav,audio/wav"
        file.hidden = true
        const choose = button(tr("选择 WAV 文件"))
        choose.onclick = () => file.click()
        file.onchange = () => {
          const selected = file.files?.[0]
          if (selected) void acquire(route, () => readWave(selected, seconds))
        }
        const microphone = button(tr("开始录音"), undefined, "primary")
        const native = import.meta.env.MODE === "ohos" || System.IsIOS()
        microphone.onclick = () => {
          if (closed || !dialog.open || !controls.contains(microphone)) return
          if (native) {
            // Keep the native clip foreground-only even after Stop, while the user
            // reviews its duration and destination. A WAV picker can leave the page.
            foreground = new AbortController()
            const { signal } = foreground
            window.addEventListener("pagehide", close, { signal })
            window.addEventListener("dsh:ohos-unavailable", close, { signal })
            document.addEventListener(
              "visibilitychange",
              () => {
                if (document.hidden) close()
              },
              { signal },
            )
          }
          void acquire(
            route,
            (signal, started) =>
              native
                ? recordOnDevice(target.generation, recordingSeconds, signal, started, e => notify(speechError(e)))
                : record(seconds, signal, started),
            recordingSeconds,
          )
        }
        const mic = native ? recordingSeconds >= 1 : canRecord()
        if (mic) controls.append(microphone)
        controls.append(choose, file)
        if (mic) controls.append(el("small", "muted", tr("录音最长 {0} 秒。", recordingSeconds)))
        else if (!native) controls.append(el("small", "muted", tr("此窗口不支持录音，可直接选择文件。")))
        controls.append(
          el(
            "small",
            "muted",
            tr("文件需为 16 kHz 单声道 PCM16 WAV，最长 {0} 秒。", Math.floor(seconds * 10) / 10),
          ),
        )
      }
      async function acquire(
        route: Route,
        read: (signal: AbortSignal, started: (finish: () => void) => void) => Promise<Clip>,
        seconds?: number,
      ) {
        choice.disabled = true
        const cancel = foreground ?? new AbortController()
        const interrupt = () => {
          if (document.hidden || !dialog.open) cancel.abort()
        }
        const hide = () => cancel.abort()
        let timer: number | undefined
        let ticker: number | undefined
        stop = hide
        if (seconds && !foreground) {
          document.addEventListener("visibilitychange", interrupt)
          window.addEventListener("pagehide", hide)
        }
        const discard = button(tr("取消"))
        discard.onclick = close
        controls.replaceChildren(discard)
        notice.textContent = seconds ? tr("等待麦克风授权…") : tr("正在读取文件…")
        notice.className = "muted"
        try {
          const audio = await read(cancel.signal, finish => {
            if (closed || cancel.signal.aborted) return
            const started = performance.now()
            const end = button(tr("停止录音"), undefined, "primary")
            const countdown = () => {
              notice.textContent = tr(
                "录音中，剩余 {0} 秒",
                Math.max(0, Math.ceil(seconds! - (performance.now() - started) / 1000)),
              )
            }
            const done = () => {
              clearTimeout(timer)
              clearInterval(ticker)
              notice.textContent = tr("正在处理录音…")
              end.disabled = true
              finish()
            }
            end.onclick = done
            controls.prepend(end)
            countdown()
            ticker = window.setInterval(countdown, 250)
            timer = window.setTimeout(done, seconds! * 1000)
          })
          if (closed) return
          if (cancel.signal.aborted) return reset()
          confirm(route, audio)
        } catch (e) {
          if (!closed) reset(cancel.signal.aborted ? "" : speechError(e))
        } finally {
          clearTimeout(timer)
          clearInterval(ticker)
          document.removeEventListener("visibilitychange", interrupt)
          window.removeEventListener("pagehide", hide)
          if (stop === hide) stop = undefined
        }
      }
      function confirm(route: Route, wav: Clip) {
        notice.textContent = tr("已选音频 {0} 秒，尚未上传。", ((wav.length - 44) / 32000).toFixed(1))
        const submit = button(
          route.location === "host-local" ? tr("确认交给主机识别") : tr("确认交给云端识别"),
          undefined,
          "primary",
        )
        const discard = button(tr("丢弃"))
        discard.onclick = () => {
          if (controls.contains(discard)) reset()
        }
        controls.replaceChildren(submit, discard)
        submit.onclick = async () => {
          if (closed || !dialog.open || !controls.contains(submit)) return
          const cancel = button(tr("停止等待"))
          controls.replaceChildren(cancel)
          notice.textContent = tr("正在识别…")
          const args = [target.generation, route.provider, route.location, route.language] as const
          const pending =
            "id" in wav
              ? service.SpeechTranscribeRecording(...args, wav.id)
              : service.SpeechTranscribe(...args, base64Audio(wav))
          stop = () => {
            void pending.cancel()
          }
          cancel.onclick = close
          try {
            const text = await pending
            stop = undefined
            if ("id" in wav) wav.consumed()
            foreground?.abort()
            if (closed || !dialog.open) return
            if (!text.trim()) return reset(tr("没有识别到文字。"))
            if (insert) {
              close()
              insert(text)
            } else {
              const output = el("textarea")
              output.rows = 4
              output.value = text
              output.setAttribute("aria-label", tr("识别结果"))
              controls.replaceChildren(
                output,
                copyButton(() => output.value),
              )
              notice.textContent = tr("仅供预览，关闭后清除。")
            }
          } catch (e) {
            if (!closed) reset(speechError(e))
          } finally {
            stop = undefined
          }
        }
      }
      choice.onchange = () => reset()
      reset()
    },
    error => {
      if (!closed) notice.textContent = speechError(error)
    },
  )
  return close
}
