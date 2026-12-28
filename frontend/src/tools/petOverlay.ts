import { System } from "@wailsio/runtime"
import { PetOverlay } from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type { PetStatus } from "../../bindings/github.com/Swkings/dsh-Go/internal/mobile/models"
import { tr, translatedLabels } from "../i18n"
import { button, el, notify } from "../ui"
import { row } from "./common"
import "./petOverlay.css"

const problems = translatedLabels({
  permission: "请在系统设置中允许“显示在其他应用上层”，再返回这里启用。",
  unavailable: "暂时无法使用悬浮桌宠，请刷新状态后重试。",
  window: "无法显示悬浮窗，请检查系统的悬浮窗权限。",
  service: "悬浮服务未能运行，请检查系统的后台运行限制。",
  image: "无法加载桌宠动画，请在工坊中重新选择桌宠。",
})

type Command = "status" | "settings" | "enable" | "disable" | "sync"

// Keep calls ordered across pet changes, including removal during an enable request.
let pending = Promise.resolve()

export function petOverlay(signal: AbortSignal, read: () => { size: number; paused: boolean; mood: string }) {
  if (import.meta.env.MODE === "ohos" || !System.IsAndroid()) return

  let enabled = false
  let syncQueued = false
  let stopPending = false
  let render: ((status?: PetStatus) => void) | undefined
  function request(action: Command, dialog?: HTMLDialogElement) {
    // A user stop survives dialog and pet teardown. Removal shares that stop until Android replies.
    const stop = action === "disable"
    if (stop && stopPending) return pending
    if (stop) stopPending = true
    // A queued sync reads the latest state when dispatched. Only decode that sheet.
    if (action === "sync" && syncQueued) return pending
    if (action === "sync") syncQueued = true
    pending = pending.then(async () => {
      if (action === "sync") syncQueued = false
      if (!stop && (signal.aborted || (dialog && (!dialog.open || document.hidden)))) return
      if (action === "sync" && !enabled) return
      const { size, paused, mood } = read()
      let status: PetStatus
      try {
        status = await PetOverlay(action, size, paused, mood)
      } catch {
        enabled = false
        if (stop) notify(tr("无法确认悬浮桌宠已关闭。如果仍在显示，请长按桌宠并选择「停用桌宠」。"))
        if (!signal.aborted) {
          if (render) render()
          else if (action === "sync") notify(problems.unavailable)
        }
        return
      } finally {
        if (stop) stopPending = false
      }
      if (stop && (!status.supported || status.enabled || status.showing || status.issue))
        notify(tr("无法确认悬浮桌宠已关闭。如果仍在显示，请长按桌宠并选择「停用桌宠」。"))
      if (signal.aborted) return
      enabled = status.supported && status.enabled && status.granted
      if (action === "sync" && status.issue && !render) notify(problems[status.issue] ?? problems.unavailable)
      if (!dialog || dialog.open) render?.(status)
    })
    return pending
  }
  const sync = () => request("sync")
  request("status")
  sync()

  function attach(dialog: HTMLDialogElement) {
    const lifetime = new AbortController()
    const options = { signal: lifetime.signal }
    const section = el("section", "ws-overlay")
    section.hidden = true
    const state = el("span", "muted")
    state.setAttribute("role", "status")
    const issue = el("p", "problem")
    issue.setAttribute("role", "alert")
    const toggle = button("")
    const refresh = button(tr("刷新状态"))
    section.append(
      row(el("strong", "", tr("跨应用桌宠")), state),
      el(
        "p",
        "",
        tr("应用进入后台后，前台服务会显示桌宠。长按打开「问一句」可查看目标对话和待处理请求。草稿保存在本机。"),
      ),
      el("p", "", tr("从小窗提问后，回复开头可能在其他应用上方显示 30 秒。轻点气泡可打开完整对话。")),
      el("p", "", tr("拖动可移动桌宠，轻点可返回应用。长按后可选择「停用桌宠」，也可从系统通知关闭。")),
      issue,
      row(toggle, refresh),
    )
    dialog.append(section)
    function show(status?: PetStatus) {
      if (!dialog.open) return
      section.hidden = !!status && !status.supported
      const active = status?.enabled || status?.showing
      state.textContent = !status ? "" : status.showing ? tr("正在悬浮") : active ? tr("已启用") : tr("未启用")
      const problem = status?.issue || (!status ? "unavailable" : !status.granted ? "permission" : "")
      issue.textContent = problem ? (problems[problem] ?? problems.unavailable) : ""
      issue.className = problem === "permission" ? "muted" : "problem"
      toggle.hidden = !status || (!active && !status.granted && problem === "unavailable")
      const command = active ? "disable" : status?.granted ? "enable" : "settings"
      toggle.textContent = active ? tr("停用") : status?.granted ? tr("启用") : tr("打开悬浮窗设置")
      toggle.onclick = () => run(command)
    }
    let latest: Promise<void>
    async function run(action: Command) {
      if (!dialog.open || document.hidden) return
      refresh.disabled = toggle.disabled = true
      const job = request(action, dialog)
      latest = job
      await job
      if (latest === job) refresh.disabled = toggle.disabled = false
    }
    const foreground = () => run("status")
    refresh.onclick = foreground
    document.addEventListener("visibilitychange", foreground, options)
    window.addEventListener("focus", foreground, options)
    signal.addEventListener("abort", () => dialog.close(), options)
    dialog.addEventListener(
      "close",
      () => {
        lifetime.abort()
        if (render === show) render = undefined
      },
      { once: true },
    )
    render = show
    foreground()
  }

  return { attach, sync, remove: () => request("disable") }
}
