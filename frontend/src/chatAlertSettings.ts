import { ChatAlertPermission } from "../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import { chatPreference, readChatPreference } from "./chatPreference"
import { tr, translatedLabels } from "./i18n"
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
  }
}

const permissions = translatedLabels({
  granted: "Android 已允许通知。",
  denied: "尚未获得通知权限。申请时可能跳转到系统设置，也可在 Android 设置中手动开启 DSH Go 的通知。",
  disabled: "系统通知已关闭，请在 Android 设置中开启 DSH Go 的通知。",
  pending: "正在等待系统确认通知权限。",
  unsupported: "此设备不支持对话通知。",
})

export function showChatAlertSettings() {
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
  const kinds = [
    toggle("completed", tr("一轮完成")),
    toggle("failed", tr("出错或被停下")),
    toggle("approval", tr("等你确认")),
    toggle("question", tr("向你提问")),
  ]
  function enable(on: boolean) {
    for (const item of kinds) item.disabled = !on
    permission.hidden = !on
  }
  enable(enabled.getAttribute("aria-checked") === "true")
  dialog.append(enabled, ...kinds, el("small", "", tr("接收远程主机提醒，需保持 App 运行且在线")), permission)

  // Returning from the Android prompt can start a fresh read before the request resolves.
  let latest = 0
  async function check(ask: boolean) {
    if (!dialog.open || document.hidden || (ask && (permission.hidden || request.hidden))) return
    const visit = ++latest
    request.hidden = refresh.disabled = true
    status.className = "muted"
    status.textContent = ask ? permissions.pending : tr("正在读取…")
    let result: string
    try {
      result = await ChatAlertPermission(ask)
    } catch {
      result = ""
    }
    if (!dialog.open || latest !== visit) return
    request.hidden = result !== "denied"
    refresh.disabled = false
    status.textContent = permissions[result] ?? tr("无法确认通知权限，请刷新状态。")
    if (!permissions[result]) status.className = "problem"
  }

  const lifetime = new AbortController()
  const read = () => void check(false)
  request.onclick = () => check(true)
  refresh.onclick = read
  document.addEventListener("visibilitychange", read, { signal: lifetime.signal })
  window.addEventListener("focus", read, { signal: lifetime.signal })
  dialog.addEventListener("close", () => lifetime.abort(), { once: true })
  dialog.showModal()
  read()
  return dialog
}
