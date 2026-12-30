import { System } from "@wailsio/runtime"
import { ChatActivityStatus, ChatAlertPermission } from "../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import { chatPreference, readChatPreference } from "./chatPreference"
import { tr } from "./i18n"
import { button, el, modal } from "./ui"
import "./chatAlertSettings.css"

const prefix = "dsh-go.chat-alerts."

export function readChatAlertPrefs() {
  return {
    enabled: readChatPreference(prefix + "enabled"),
    completed: readChatPreference(prefix + "completed"),
    failed: readChatPreference(prefix + "failed"),
    approval: readChatPreference(prefix + "approval"),
    question: readChatPreference(prefix + "question"),
    live: readChatPreference(prefix + "live"),
  }
}

export function showChatAlertSettings() {
  const ohos = import.meta.env.MODE === "ohos"
  const platform = ohos ? "HarmonyOS" : System.IsIOS() ? "iOS" : "Android"
  const pending = tr("正在等待 {0} 确认通知权限。", platform)
  const permissions = new Map([
    ["granted", tr("{0} 已允许通知。", platform)],
    ["denied", tr("尚未获得通知权限。申请时可能跳转到系统设置，也可在 {0} 设置中手动开启 DSH Go 的通知。", platform)],
    ["disabled", tr("系统通知已关闭，请在 {0} 设置中开启 DSH Go 的通知。", platform)],
    ["pending", pending],
    ["unsupported", tr("此设备不支持对话通知。")],
  ])
  const dialog = modal(tr("对话通知"))
  dialog.className = "chat-alert-settings"
  const permission = el("section")
  const status = el("p", "muted")
  status.setAttribute("role", "status")
  const request = button(tr("申请通知权限"), undefined, "primary")
  const refresh = button(tr("刷新状态"))
  const actions = el("div", "actions")
  actions.append(request, refresh)
  permission.append(status, actions)

  const toggle = (key: keyof ReturnType<typeof readChatAlertPrefs>, label: string) =>
    chatPreference(dialog, prefix + key, button(label), label, tr("无法确认通知设置已保存，请重试。"), on => {
      if (key === "enabled") enable(on)
      document.dispatchEvent(new CustomEvent("dsh:alert-prefs"))
    })

  const enabled = toggle("enabled", tr("允许通知"))
  const activity = toggle("live", ohos ? tr("显示进度通知") : tr("显示实时活动"))
  const detail = el("p", "muted")
  detail.hidden = true
  let unsupported = false
  const kinds = [
    toggle("completed", tr("一轮完成")),
    toggle("failed", tr("出错或被停下")),
    toggle("approval", tr("等你确认")),
    toggle("question", tr("向你提问")),
    activity,
  ]
  function enable(on: boolean) {
    for (const item of kinds) item.disabled = !on
    if (unsupported) activity.disabled = true
    permission.hidden = !on
  }
  enable(enabled.getAttribute("aria-checked") === "true")
  const requirement =
    platform === "iOS"
      ? tr("接收远程主机提醒时请保持应用在前台。切到后台后，iOS 可能会暂停连接。")
      : tr("接收远程主机提醒，需保持 App 运行且在线")
  dialog.append(enabled, ...kinds, detail, el("small", "", requirement), permission)

  // Returning from system settings can start a fresh read before the request resolves.
  let latest = 0
  let pendingRead: number | undefined
  let blocked = false
  let liveBlocked = false
  async function checkActivity(visit: number) {
    const state = await ChatActivityStatus().catch(() => "")
    if (!dialog.open || visit !== latest) return
    if (liveBlocked && state === "granted") document.dispatchEvent(new Event("dsh:alert-granted"))
    liveBlocked = state === "disabled"
    unsupported = state === "unsupported"
    activity.disabled = unsupported || !!permission.hidden
    detail.hidden = state === "granted"
    if (unsupported) detail.textContent = tr("当前系统不支持实时活动")
    else if (state === "disabled") detail.textContent = tr("实时活动权限未开")
    else if (!detail.hidden) detail.textContent = tr("无法确认通知权限，请刷新状态。")
  }
  async function check(ask: boolean) {
    clearTimeout(pendingRead)
    if (!dialog.open || document.hidden || (ask && (permission.hidden || request.hidden))) return
    const visit = ++latest
    if (!ohos) void checkActivity(visit)
    const waiting = status.textContent === pending && !ask
    request.hidden = refresh.disabled = true
    status.className = "muted"
    status.textContent = ask || waiting ? pending : tr("正在读取…")
    let result: string
    try {
      result = await ChatAlertPermission(ask)
    } catch {
      result = ""
    }
    if (!dialog.open || latest !== visit) return
    if (blocked && result === "granted") document.dispatchEvent(new Event("dsh:alert-granted"))
    blocked = result !== "granted"
    request.hidden = result !== "denied"
    refresh.disabled = false
    const message = permissions.get(result)
    status.textContent = message ?? tr("无法确认通知权限，请刷新状态。")
    if (!message) status.className = "problem"
    // The platform's permission callback can arrive after the window regains focus.
    if (result === "pending" && !document.hidden && !permission.hidden)
      pendingRead = window.setTimeout(read, 750)
  }

  const lifetime = new AbortController()
  const read = () => void check(false)
  request.onclick = () => check(true)
  refresh.onclick = read
  document.addEventListener("visibilitychange", read, { signal: lifetime.signal })
  window.addEventListener("focus", read, { signal: lifetime.signal })
  dialog.addEventListener("close", () => {
    clearTimeout(pendingRead)
    lifetime.abort()
  }, { once: true })
  dialog.showModal()
  read()
  return dialog
}
