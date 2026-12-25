import { tr } from "../i18n"
import { agent } from "../api"
import { el } from "../ui"
import { action, card, confirmAction, row } from "./common"
import { choice, configPanel, secretInput, type Refresh } from "./agentConfig"
import type { Frame } from "./agentTranscript"

export function loginFor(backend: Frame, refresh: Refresh) {
  const { dialog, body, notice, report, run } = configPanel(tr("{0} · 本机登录", backend.label))
  const id = backend.id
  const status = el("p", "muted", tr("正在检查账号状态…"))
  const controls = el("div", "tool-list")
  const check = run(tr("检查状态"), () => send("status"))
  let timer: number | undefined
  let generation = 0
  let last = ""
  body.append(row(status, check), controls)
  if (backend.activeChannel || backend.apiKey)
    body.prepend(el("small", "", tr("已启用模型渠道或 API 密钥。要使用账号登录，请先停用相关配置。")))

  async function send(action: string, args: Frame = {}) {
    window.clearTimeout(timer)
    const request = ++generation
    const data = await agent("auth", { backend: id, action, ...args })
    if (!dialog.open || request !== generation) return
    notice.textContent = ""
    const waiting = data.state === "starting" || data.state === "waiting"
    if (waiting)
      timer = window.setTimeout(() => void send("status", { loginId: data.loginId }).catch(report), 2000)
    // A status poll must not replace a paste-code input being edited.
    const signature = waiting
      ? JSON.stringify([data.loginId, data.state, data.input, data.site, data.hasCode, data.prompt])
      : JSON.stringify(data)
    if (signature === last && action === "status") return
    last = signature
    controls.replaceChildren()
    if (waiting) return challenge(data)
    const success = data.state === "done" || data.state === "completed"
    const state: Record<string, string> = {
      cancelled: tr("已取消登录"),
      failed: tr("登录失败，请检查本机 CLI 或重试"),
      "timed-out": tr("登录已超时"),
    }
    const signedIn = success || data.auth === "ok" || data.auth === "ready"
    status.textContent =
      state[data.state] ||
      (signedIn ? tr("已登录") : data.auth === "missing" ? tr("尚未登录") : tr("登录状态未知"))
    if (success || action === "logout") await refresh()
    if (data.method === "providers") {
      for (const p of data.providers) provider(p)
      if (!data.providers.length) controls.append(el("p", "", tr("未检测到可用的 Pi 提供商。")))
    } else if (signedIn) {
      controls.append(actionSwitch())
    } else controls.append(run(tr("开始登录"), () => send("login"), "primary"))
  }

  function actionSwitch() {
    return action(tr("切换账号"), () =>
      confirmAction(
        tr("切换本机账号"),
        id === "codex"
          ? tr("Codex 会先注销当前账号。即使登录未完成，原账号也会退出。")
          : tr("继续将启动新的 CLI 登录。"),
        () => send("login", { force: true }),
      ),
    )
  }

  function provider(p: Frame) {
    const ready = p.state === "ready"
    const item = card(
      p.name || p.id,
      ready ? (p.via === "oauth" ? tr("已登录") : tr("已使用 API 密钥")) : tr("尚未登录"),
    )
    const actions = row()
    const provider = p.id
    if (p.oauth) actions.append(run(tr("浏览器登录"), () => send("login", { provider, type: "oauth" })))
    if (p.apiKey) actions.append(run(tr("使用 API 密钥"), () => send("login", { provider, type: "api_key" })))
    if (ready)
      actions.append(
        action(
          tr("注销"),
          () =>
            confirmAction(tr("注销提供商"), tr("将注销本机 Pi 中的 {0}。", p.name || p.id), () =>
              send("logout", { provider }),
            ),
          "danger",
        ),
      )
    item.append(actions)
    controls.append(item)
  }

  function challenge(data: Frame) {
    const { loginId, site, prompt } = data
    const target = { backend: id, loginId, site }
    status.textContent = data.state === "starting" ? tr("正在启动登录…") : tr("等待登录确认…")
    if (site) controls.append(run(tr("打开 {0}", site), () => agent("auth-open", target), "primary"))
    if (data.hasCode)
      controls.append(
        run(tr("复制一次性设备码"), async () => {
          await agent("auth-copy", target)
          status.textContent = tr("已复制。请粘贴至刚打开的登录页。")
        }),
      )
    if (data.input || prompt) {
      const input =
        prompt?.type === "select"
          ? choice(tr("登录方式"), Object.fromEntries(prompt.options.map((item: Frame) => [item.id, item.label])))
          : secretInput(
              dialog,
              prompt && prompt.type !== "code" ? tr("输入提供商要求的信息") : tr("粘贴授权码或回调地址"),
            )
      controls.append(
        input,
        run(
          tr("提交"),
          async () => {
            if (!input.value) throw new Error(tr("请填写授权信息。"))
            const code = input.value
            input.value = ""
            await send("submit", { loginId, code })
          },
          "primary",
        ),
      )
    }
    controls.append(run(tr("取消登录"), () => send("cancel", { loginId }), "danger"))
  }
  dialog.addEventListener("close", () => window.clearTimeout(timer))
  void send("status").catch(report)
}
