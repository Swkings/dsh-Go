import { locale, tr } from "../i18n"
import { el } from "../ui"
import { row } from "./common"
import type { Sheet } from "./porchForms"
import { act, hint } from "./porchView"
import { explain, workshopCall } from "./workshopModel"

export interface Account {
  worker: string
  account: string
  accountId?: string
  login?: string
}

interface Flow {
  flowId: string
  userCode: string
  wait: number
  expiresAt: number
}

// The Workshop owns the OAuth credential. Completing device sign-in only
// refreshes the local account here; claiming an island requires its own review.
export function whaleAccount(sheet: Sheet, show: (session?: Account) => void) {
  const { dialog, error } = sheet
  const owner = new AbortController()
  const buttons = dialog.querySelector("fieldset")!
  let session: Account | undefined
  let timer: number | undefined
  let flow: string | undefined
  const clear = () => {
    clearTimeout(timer)
    if (flow) void workshopCall("authorCancel", { flowId: flow }).catch(() => {})
    flow = undefined
  }
  dialog.addEventListener(
    "close",
    () => {
      owner.abort()
      clear()
    },
    { once: true },
  )

  const call = <T>(action: string, args: Record<string, unknown> = {}) =>
    workshopCall<T>(action, args, owner.signal)

  async function run(task: () => Promise<void>) {
    if (buttons.disabled || !dialog.open) return
    buttons.disabled = true
    error.textContent = ""
    try {
      await task()
    } catch (reason) {
      if (!dialog.open) return
      clear()
      show(session)
      const code = reason instanceof Error ? reason.message : String(reason)
      error.textContent = /^(workshop_[a-z_]+|vault\/unavailable)$/.test(code)
        ? explain(code)
        : tr("暂时无法验证 GitHub 身份，请稍后重试。")
    } finally {
      buttons.disabled = false
    }
  }

  async function read() {
    session = await call<Account>("authorSession")
    if (dialog.open) show(session)
  }
  function login() {
    const agree = act(
      tr("同意并登录 GitHub"),
      () =>
        run(async () => {
          const data = await call<Flow>("authorLogin", {
            worker: session!.worker,
            account: session!.account,
            consent: true,
          })
          flow = data.flowId
          if (!dialog.open) {
            clear()
            return
          }
          const open = act(
            tr("打开 GitHub 授权页"),
            async () => {
              try {
                await call("authorBrowser")
              } catch {
                if (dialog.open) error.textContent = tr("无法打开该链接。")
              }
            },
            "primary",
          )
          sheet.show(
            hint(tr("在 github.com/login/device 输入下方代码，仅授权本次登录。")),
            el("strong", "whale-code", data.userCode),
            hint(tr("{0} 到期", new Date(data.expiresAt).toLocaleTimeString(locale()))),
            row(
              act(tr("取消"), () => dialog.close()),
              open,
            ),
          )
          const poll = () =>
            run(async () => {
              const info = await call<{ wait?: number; ok?: boolean }>("authorPoll", { flowId: data.flowId })
              if (!dialog.open) return
              if (info.wait) {
                timer = window.setTimeout(poll, info.wait)
                return
              }
              if (!info.ok) throw new Error("workshop_bad_response")
              flow = undefined
              await read()
            })
          timer = window.setTimeout(poll, data.wait)
        }),
      "primary",
    )
    sheet.show(
      hint(tr("鲸屿与创意工坊共用 GitHub 登录。仅读取公开身份，不申请仓库权限。登录凭据保存在本机安全存储中。")),
      el("small", "", session!.worker + " · " + session!.account),
      row(
        act(tr("返回"), () => show(session)),
        agree,
      ),
    )
  }
  function logout() {
    sheet.show(
      el("strong", "", "GitHub · @" + session!.login),
      hint(tr("同时退出本机创意工坊。已申领的编号和名片上的公开信息不变。")),
      row(
        act(tr("返回"), () => show(session)),
        act(
          tr("退出登录"),
          () =>
            run(async () => {
              await call("authorLogout", { accountId: session!.accountId })
              session = undefined
              await read()
            }),
          "danger",
        ),
      ),
    )
  }
  return { refresh: () => run(read), login, logout }
}
