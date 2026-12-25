import { Events } from "@wailsio/runtime"
import { Companion } from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import { locale, tr, translatedLabels } from "../i18n"
import { requestID } from "../requestID"
import { button, el } from "../ui"
import { row } from "./common"

interface Source {
  connection: string
  storeId: string
}

interface Run {
  runKind: "build" | "test" | "command"
  result: "succeeded" | "failed" | "cancelled" | "not_run" | "unknown"
  exitCode: number | null
  durationMs: number | null
}

const kinds = translatedLabels({ build: "构建", test: "测试", command: "命令" })
const outcomes = translatedLabels({
  succeeded: "这条命令执行成功。",
  failed: "这条执行命令失败了。",
  cancelled: "这条执行命令已取消。",
  not_run: "这条命令没有执行。",
  unknown: "这条命令的结果尚不明确。",
})
const errors = translatedLabels({
  "companion/forbidden": "主机拒绝访问伙伴数据。",
  "companion/store-changed": "主机或记忆库已更换。请刷新后重新核对。",
  "companion/signals-capacity": "当前主机的订阅已满，请稍后再试。",
})

function runLine(run: Run) {
  const result =
    run.runKind === "test" && run.result === "succeeded"
      ? tr("测试命令执行成功，测试数量未知。")
      : (outcomes[run.result] ?? outcomes.unknown)
  const details: string[] = []
  if (run.exitCode != null) details.push(tr("退出码 {0}", run.exitCode))
  if (run.durationMs != null) {
    const seconds = run.durationMs >= 1000
    const format = new Intl.NumberFormat(locale(), { style: "unit", unit: seconds ? "second" : "millisecond" })
    details.push(format.format(run.durationMs / (seconds ? 1000 : 1)))
  }
  const line = el("li")
  line.append(el("strong", "", kinds[run.runKind]), el("span", "", result), el("small", "", details.join(" · ")))
  return line
}

export function companionSignals() {
  const element = el("section", "tool-card companion-signals")
  element.hidden = true
  let source: Source | undefined
  let probe: ReturnType<typeof Companion> | undefined
  let stop: (() => void) | undefined

  function reset() {
    source = undefined
    stop?.()
    void probe?.cancel()
    probe = undefined
    element.hidden = true
    element.replaceChildren()
  }

  async function bind(target: Source, refresh = false) {
    if (
      source?.connection === target.connection &&
      source.storeId === target.storeId &&
      (!refresh || stop || probe)
    )
      return
    reset()
    source = target
    const { connection } = target
    let capability: { available: boolean; generation: string }
    try {
      capability = await (probe = Companion("signals", { connection }))
    } catch {
      // Optional on older hosts. A manual refresh checks for support again.
      return
    } finally {
      if (source === target) probe = undefined
    }
    if (source !== target || !capability?.available || !capability.generation) return

    const toggle = button(tr("开始留意"))
    const status = el("small")
    status.setAttribute("role", "status")
    const list = el("ol")
    const skipped = el("small")
    const intro = el(
      "p",
      "muted",
      tr("只在小屋前台显示当前主机的新运行结果，不含命令内容或输出，不发送给模型。离开或切到后台会停止并清空。"),
    )
    element.replaceChildren(row(el("h3", "", tr("留意别的对话")), toggle), intro, status, list, skipped)
    element.hidden = false

    function fail(reason: unknown) {
      const code = reason instanceof Error ? reason.message : String(reason)
      toggle.hidden = true
      status.classList.add("problem")
      status.textContent = errors[code] ?? tr("无法继续接收运行结果。请刷新后再开启。")
    }

    async function start() {
      const watchId = requestID()
      let ready = false
      toggle.textContent = tr("停止留意")
      status.textContent = tr("正在连接…")
      const off = Events.On("companion:signals:" + watchId, ({ data }) => {
        if (stop !== close) return
        if (data.type === "done") {
          detach()
          fail(data.error)
        } else if (data.type === "ready") {
          ready = true
          status.textContent = tr("正在留意新结果，最多保留 8 条，每条 10 分钟。")
        } else if (ready && data.type === "results") {
          list.replaceChildren(...(data.items ?? []).map(runLine))
          skipped.textContent = data.overflow ? tr("因频率限制，本次有 {0} 条结果未显示。", data.overflow) : ""
        }
      })
      function detach() {
        stop = undefined
        off()
        status.textContent = skipped.textContent = ""
        list.replaceChildren()
        toggle.textContent = tr("开始留意")
      }
      async function close() {
        detach()
        toggle.disabled = true
        // Unsubscribe locally now. The service can retire only a registered watch.
        try {
          await started
          await Companion("stopSignals", { connection, watchId })
        } catch (e) {
          if (source === target) fail(e)
        } finally {
          toggle.disabled = false
        }
      }
      stop = close
      const started = Companion("watchSignals", {
        connection,
        generation: capability.generation,
        watchId,
        consent: true,
      })
      try {
        await started
      } catch (e) {
        if (stop !== close) return
        detach()
        fail(e)
      }
    }
    toggle.onclick = () => {
      if (source !== target || toggle.hidden || document.hidden) return
      if (stop) stop()
      else void start()
    }
  }

  function visibility() {
    if (document.hidden) stop?.()
  }
  document.addEventListener("visibilitychange", visibility)
  function dispose() {
    document.removeEventListener("visibilitychange", visibility)
    reset()
  }
  return { element, bind, reset, dispose }
}
