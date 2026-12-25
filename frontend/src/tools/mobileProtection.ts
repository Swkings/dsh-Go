import { api } from "../api"
import { tr } from "../i18n"
import { button, el } from "../ui"
import { card, row } from "./common"

interface Protection {
  supported: boolean
  permissionStatus: string
  taskEnabled: boolean
  taskActive: boolean
  cleanupPending: boolean
  error: string
}

function status(state: Protection) {
  if (state.cleanupPending) return tr("上次后台保护正在收尾，稍等片刻。")
  if (state.permissionStatus === "unknown") return tr("后台保护暂不可用，请稍后重试。")
  if (!state.supported || state.permissionStatus !== "eligible")
    return tr("当前版本或设备不支持系统连续任务。长任务建议留在前台或使用远程主机。")
  if (state.error) return tr("后台保护暂不可用，请稍后重试。")
  if (state.taskActive) return tr("系统连续任务保护正在运行")
  return state.taskEnabled ? tr("已启用，切到后台时按需申请。") : tr("未启用")
}

export class MobileProtection {
  readonly root = card(tr("连续任务保护"), tr("仅在本机任务期间申请系统长时任务，能否生效视版本和系统许可而定。"))
  private state = el("p")
  private problem = el("p", "problem")
  private toggle = button("")
  private refresh = button(tr("刷新状态"))
  private closed = false
  private foreground = () => {
    if (!document.hidden) void this.read()
  }

  constructor() {
    this.state.setAttribute("role", "status")
    this.problem.setAttribute("role", "alert")
    this.toggle.hidden = true
    this.refresh.onclick = () => this.read()
    this.root.append(this.state, this.problem, row(this.toggle, this.refresh))
    document.addEventListener("visibilitychange", this.foreground)
    void this.read()
  }

  close() {
    this.closed = true
    document.removeEventListener("visibilitychange", this.foreground)
    this.root.remove()
  }

  private async read(wanted?: boolean) {
    if (this.closed || this.refresh.disabled || document.hidden) return
    this.refresh.disabled = this.toggle.disabled = true
    let failed = false
    try {
      if (wanted != null) {
        try {
          const result = await api.mobileEngine(wanted ? "background-enable" : "background-disable")
          failed = !!result.error || result.taskEnabled !== wanted
        } catch {
          failed = true
        }
        if (this.closed) return
      }
      // A saved preference establishes neither system eligibility nor an active lease.
      const actual = (await api.mobileEngine("background")) as Protection
      if (this.closed) return
      this.state.textContent = status(actual)
      const storageFailed = actual.error === "mobile/ohos-background-storage"
      failed ||= storageFailed || (wanted != null && actual.taskEnabled !== wanted)
      // A failed write disables admission in memory, but the previous
      // preference may still be on disk. Let the user retry revocation.
      const canDisable = actual.taskEnabled || storageFailed
      const canEnable =
        actual.supported &&
        actual.permissionStatus === "eligible" &&
        !actual.cleanupPending &&
        !actual.taskActive &&
        !actual.error
      this.toggle.hidden = !canDisable && !canEnable
      this.toggle.textContent = canDisable ? tr("停用") : tr("启用")
      this.toggle.setAttribute("aria-label", this.toggle.textContent + " · " + tr("连续任务保护"))
      this.toggle.onclick = this.toggle.hidden ? null : () => this.read(!canDisable)
    } catch {
      if (this.closed) return
      this.state.textContent = tr("后台保护暂不可用，请稍后重试。")
      this.toggle.hidden = true
      this.toggle.onclick = null
      failed = wanted != null
    } finally {
      if (!this.closed) {
        this.problem.textContent = failed ? tr("后台保护更新失败，请查看状态后重试。") : ""
        this.refresh.disabled = this.toggle.disabled = false
      }
    }
  }
}
