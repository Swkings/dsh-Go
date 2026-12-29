import { translatedLabels, tr } from "../i18n"
import { Smartphone } from "lucide"
import { api } from "../api"
import type { Tool } from "../shell"
import { el, errorText } from "../ui"
import { action, card, confirmAction, row } from "./common"
import { MobileProtection } from "./mobileProtection"

const errors = translatedLabels({
  "mobile/missing-asset": "此安装包缺少运行时资源，请使用包含引擎的安装包。",
  "mobile/invalid-runtime": "无法读取内置运行时，请检查安装包与手机架构。",
  "mobile/service": "无法启动前台服务，请在应用内重试。",
  "mobile/install": "安装失败。请检查手机可用空间和内置资源完整性后重试。",
  "mobile/restart-stale": "引擎状态已变化，请重新确认重启。",
  "mobile/restart-timeout": "等待引擎停止超时，已取消重启。请在停止后手动启动。",
  "mobile/timeout": "等待引擎就绪超时，请使用 PRoot 重试。",
  "mobile/start": "启动失败，请使用 PRoot 重试。",
  "mobile/safe-unavailable": "无法准备安全模式，请检查内置运行时和恢复目录。",
  "mobile/safe-preflight": "启动环境或补丁会影响安全模式。请检查配置后重试，原文件未移动。",
  "mobile/exited": "引擎意外退出，请重新启动。",
  "mobile/ios-lifecycle": "前后台状态同步失败，正在重试。",
  "mobile/ios-memory": "已达到内存上限，引擎已停止。",
  "mobile/ohos-runtime": "鸿蒙引擎未就绪，请检查内置运行时。",
  "mobile/ohos-stop": "未能确认鸿蒙引擎已停止，请检查本机任务后重试。",
  "mobile/ohos-restart": "请重新打开应用",
  "mobile/ios-reset": "本机重置尚未完成，暂时无法启动。",
})

const phases = translatedLabels({
  restart: "请重新打开应用",
  checking: "正在检查运行时…",
  installing: "正在安装",
  starting: "正在启动…",
  ready: "正在运行",
  stopping: "正在停止…",
  missing: "运行时不可用",
  unavailable: "当前版本仅支持远程连接",
})

export const mobileEngine: Tool = {
  id: "mobile-engine",
  get label() {
    return tr("手机引擎")
  },
  get group() {
    return tr("连接")
  },
  icon: Smartphone,
  mount(root, ctx) {
    const info = card(tr("本机 DSH"), phases.checking)
    info.setAttribute("aria-live", "polite")
    const controls = row()
    const error = el("p", "problem")
    const notice = card(tr("运行范围"))
    notice.hidden = true
    const phone = el("section", "tool-card")
    phone.hidden = true
    root.append(info, controls, error, phone, notice)

    let closed = false
    let timer: number
    let last = ""
    let generation = 0
    let stopping = false
    let prompt: HTMLDialogElement | undefined
    let protection: MobileProtection | undefined

    function showProtection(visible: boolean) {
      if (visible && !protection) {
        protection = new MobileProtection()
        notice.before(protection.root)
      } else if (!visible && protection) {
        protection.close()
        protection = undefined
      }
    }

    function confirmEngine(title: string, detail: string, command: string) {
      const dialog = confirmAction(title, detail, async () => {
        if (closed || !dialog.open || prompt !== dialog) return
        await update(command)
      })
      prompt = dialog
    }

    async function update(command = "status") {
      clearTimeout(timer)
      const id = ++generation
      const restarting = command.startsWith("restart:")
      try {
        if (command === "install" || command === "start" || command === "safe") {
          last = ""
          info.replaceChildren(el("h3", "", command === "install" ? phases.installing : phases.starting))
          if (command === "install") info.append(el("progress"))
          controls.replaceChildren()
          error.textContent = ""
        }
        if (restarting) {
          controls.replaceChildren()
          phone.hidden = true
          last = ""
        }
        const state = await api.mobileEngine(command)
        if (closed || generation !== id) return
        showProtection(
          state.method === "ohos-embedded" &&
            (state.phase === "ready" || (state.phase === "idle" && state.current)),
        )
        if (restarting && state.phase === "stopping" && !state.error && ctx.connectedMobile) {
          await ctx.disconnect()
          return
        }
        if (command === "stop") stopping = ["stopping", "idle", "restart"].includes(state.phase)
        if (stopping && (state.phase === "idle" || state.phase === "restart")) {
          stopping = false
          if ((!state.error || state.phase === "restart") && ctx.connectedMobile) {
            await ctx.disconnect()
            return
          }
        }
        if (["checking", "installing", "starting", "stopping", "ready"].includes(state.phase)) {
          timer = window.setTimeout(() => update(), state.phase === "ready" ? 3000 : 700)
        }
        const revision = JSON.stringify(state)
        if (last === revision) return
        prompt?.close()
        last = revision
        const phase = state.phase
        const ios = state.method === "ios-embedded"
        const ohos = state.method === "ohos-embedded"
        notice.hidden = phase === "unavailable"
        notice.replaceChildren(
          el("h3", "", tr("运行范围")),
          el(
            "p",
            "muted",
            ohos
              ? tr(
                  "本机引擎仅监听回环地址。鸿蒙可能暂停后台任务。每次打开应用只能启动一次 Node.js，停止后请彻底退出并重新打开应用。",
                )
              : ios
                ? tr(
                    "NodeMobile 仅监听本机回环地址。iOS 可能在后台暂停引擎。回到前台后，如引擎重启，请重新连接并检查任务结果。",
                  )
                : tr(
                    "引擎在应用私有目录中运行，仅监听本机回环地址。切换页面或断开会话后，前台服务仍会运行，直到停止引擎或系统回收进程。",
                  ),
          ),
        )
        const title = phase === "idle" ? (state.current ? tr("已安装") : tr("需要安装或更新")) : phases[phase]
        info.replaceChildren(el("h3", "", tr("本机 DSH · {0}", title)))
        if (state.safe) info.append(el("strong", "", tr("本次启动使用安全模式")))
        if (state.dsh) info.append(el("p", "muted", "DSH " + state.dsh + " · Node.js " + state.node))
        error.textContent =
          ios && state.error === "mobile/start"
            ? tr("无法启动 NodeMobile，请检查内置运行时。")
            : errors[state.error] || state.error
        controls.replaceChildren()
        phone.hidden = true
        if (phase === "idle" && !state.current) {
          info.append(el("p", "", tr("从安装包校验并解压运行时。升级会保留已有用户目录与配置。")))
          controls.append(action(tr("安装内置运行时"), () => update("install"), "primary"))
        }
        if (phase === "idle" && state.current) {
          const label = ohos ? tr("启动鸿蒙引擎") : ios ? tr("启动 NodeMobile") : tr("启动 PRoot")
          controls.append(action(label, () => update("start"), "primary"))
          if (state.direct) {
            info.append(el("p", "muted", tr("直启可减少启动开销，文件不兼容时会自动回到 PRoot。")))
            controls.append(action(tr("直启"), () => update("direct")))
          }
          if (state.safeAvailable) {
            controls.append(
              action(tr("以安全模式启动"), () => {
                confirmEngine(
                  tr("以安全模式启动本机引擎？"),
                  tr(
                    "本次使用 PRoot 和独立配置，停用用户插件与手机操作。引擎仍能访问原目录。停止后可按常规方式启动。",
                  ),
                  "safe",
                )
              }),
            )
          }
        }
        if (phase === "installing") {
          const progress = el("progress")
          progress.max = 100
          if (state.progress > 0) progress.value = state.progress
          progress.setAttribute("aria-label", tr("安装进度"))
          info.append(
            row(progress, el("span", "", state.progress === 100 ? tr("正在应用更新…") : state.progress + "%")),
          )
        }
        if (phase === "ready") {
          info.append(
            el(
              "p",
              "",
              tr(
                "启动方式 · {0}",
                ohos
                  ? tr("鸿蒙内置 Node.js")
                  : ios
                    ? "NodeMobile"
                    : state.method === "direct"
                      ? tr("直启")
                      : "PRoot",
              ),
            ),
          )
          controls.append(action(tr("连接本机"), ctx.connectMobile, "primary"))
          const launch = state.restartRevision
          if (!ohos && Number.isSafeInteger(launch) && launch > 0) {
            controls.append(
              action(tr("重启引擎"), () =>
                confirmEngine(
                  tr("重启手机引擎？"),
                  tr("本机任务将被中断。引擎会沿用原启动设置。就绪后请手动重新连接。"),
                  `restart:${launch}`,
                ),
              ),
            )
          }
          if (["off", "confirming", "ready", "pending"].includes(state.phone)) {
            phone.hidden = false
            phone.replaceChildren(
              el("h3", "", tr("前台系统操作")),
              el(
                "p",
                "muted",
                tr("仅可打开拨号盘、新建日程页面、地图搜索或短信草稿。每次操作须在手机上确认，切到后台或锁屏即撤销授权。"),
              ),
              el("p", "", tr("短信草稿仅可在能核实的默认短信应用中打开。收件人留空，须由你手动发送。")),
              state.phone === "off"
                ? action(tr("申请启用"), () => update("phone-enable"))
                : row(
                    el("span", "", state.phone === "ready" ? tr("已启用") : tr("等待手机确认…")),
                    action(tr("撤销授权"), () => update("phone-stop"), "danger"),
                  ),
            )
          }
        }
        if (phase === "ready" || phase === "starting") {
          controls.append(
            action(
              tr("停止引擎"),
              () => confirmEngine(tr("停止手机引擎？"), tr("本机正在运行的任务将被中断。"), "stop"),
              "danger",
            ),
          )
        }
      } catch (e) {
        if (closed || generation !== id) return
        prompt?.close()
        showProtection(false)
        last = ""
        error.textContent = restarting ? tr("未能确认重启，请重新检查引擎状态。") : errorText(e)
        phone.hidden = true
        controls.replaceChildren(action(tr("重新检查"), () => update()))
      }
    }
    void update()
    return () => {
      closed = true
      prompt?.close()
      showProtection(false)
      clearTimeout(timer)
    }
  },
}
