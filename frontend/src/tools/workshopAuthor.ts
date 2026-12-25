import { locale, tr, translatedLabels } from "../i18n"
import { maskSecrets } from "../privacy"
import { button, el, errorText, modal } from "../ui"
import { field, row } from "./common"
import { type Entry, explain, workshopCall } from "./workshopModel"
import {
  type Metadata,
  type Plan,
  type UploadOptions,
  publicationForm,
  publicationInfo,
  reviewPlan,
} from "./workshopPublish"
import "./workshopAuthor.css"

interface Session {
  worker: string
  account: string
  accountId?: string
  login?: string
  pending?: Plan
  problem?: string
}
interface Login {
  flowId: string
  userCode: string
  expiresAt: number
  wait: number
}
interface Submission {
  submissionId: string
  metadata: Metadata
  status: string
  createdAt: string
  updatedAt: string
  review?: { reason: string }
  withdrawal?: { reason: string }
}
interface Listing extends UploadOptions {
  entries: Submission[]
  next: string
}
interface Result {
  submission: Submission
  cleanupFailed?: boolean
}

const states = translatedLabels({
  draft: "草稿",
  pending: "待审核",
  approved: "已批准",
  rejected: "已拒绝",
  withdrawn: "已撤回",
})

export function openSubmissions(library: Entry[], categories: Record<string, string>, signal: AbortSignal) {
  const dialog = modal(tr("我的投稿"))
  dialog.className = "ws-author"
  const content = el("section")
  const error = el("p", "problem")
  error.setAttribute("role", "alert")
  const status = el("p")
  status.setAttribute("role", "status")
  dialog.append(content, status, error)
  let session: Session
  let timer: number | undefined
  let flow: string | undefined
  let preview: string | undefined
  let busy = false
  const page = new AbortController()
  const call = <T>(action: string, args: Record<string, unknown> = {}) =>
    workshopCall<T>(action, { accountId: session?.accountId, ...args }, page.signal)
  const clearFlow = () => {
    clearTimeout(timer)
    if (flow) void workshopCall("authorCancel", { flowId: flow }).catch(() => {})
    flow = undefined
  }
  dialog.addEventListener("close", () => {
    page.abort()
    clearFlow()
    if (preview)
      void workshopCall("authorRelease", { accountId: session.accountId, submissionId: preview }).catch(() => {})
  })
  signal.addEventListener("abort", () => dialog.close(), { once: true, signal: page.signal })
  function show(...nodes: HTMLElement[]) {
    content.replaceChildren(...nodes)
    error.textContent = ""
    dialog.scrollTop = 0
  }
  async function run(fn: () => Promise<void>, mutation = false) {
    if (busy || !dialog.open) return
    busy = content.inert = true
    const close = dialog.querySelector<HTMLButtonElement>("header button")!
    close.disabled = mutation
    dialog.oncancel = mutation ? e => e.preventDefault() : null
    status.textContent = tr("正在处理…")
    error.textContent = ""
    try {
      await fn()
    } catch (e) {
      if (page.signal.aborted) return
      if (errorText(e).includes("workshop_account_auth_")) signIn()
      error.textContent = explain(e)
    } finally {
      status.textContent = ""
      close.disabled = busy = content.inert = false
      dialog.oncancel = null
    }
  }
  function action(title: string, fn: () => Promise<void>, style = "", mutation = false) {
    const b = button(title, undefined, style)
    b.onclick = () => void run(fn, mutation)
    return b
  }
  function back() {
    return action(tr("返回列表"), home)
  }

  function signIn() {
    clearFlow()
    const start = action(
      tr("同意并登录 GitHub"),
      async () => {
        const login = await call<Login>("authorLogin", {
          worker: session.worker,
          account: session.account,
          consent: true,
        })
        flow = login.flowId
        if (!dialog.open) {
          clearFlow()
          return
        }
        const open = button(tr("打开 GitHub 授权页"))
        open.onclick = async () => {
          try {
            await workshopCall("authorBrowser")
          } catch (e) {
            error.textContent = explain(e)
          }
        }
        const cancel = button(tr("取消"))
        cancel.onclick = () => dialog.close()
        show(
          el("p", "", tr("在 github.com/login/device 输入下方代码，仅授权本次登录。")),
          el("strong", "ws-user-code", login.userCode),
          el("p", "", tr("{0} 到期", new Date(login.expiresAt).toLocaleTimeString(locale()))),
          row(cancel, open),
        )
        const poll = async () => {
          try {
            const result = await call<{ wait?: number; ok?: boolean }>("authorPoll", { flowId: login.flowId })
            if (!dialog.open) return
            if (result.wait) {
              timer = window.setTimeout(() => void run(poll), result.wait)
              return
            }
            if (!result.ok) throw new Error("workshop_bad_response")
            flow = undefined
            await home()
          } catch (e) {
            if (flow) signIn()
            throw e
          }
        }
        timer = window.setTimeout(() => void run(poll), login.wait)
      },
      "primary",
    )
    show(
      el("p", "", tr("登录后可投稿和管理自己的作品。GitHub 授权仅用于读取公开身份，无需仓库权限。")),
      el(
        "p",
        "",
        tr(
          "令牌保存在本机安全存储中。请求投稿服务时会发送给 {0}，由它向 {1} 核验身份。",
          session.worker,
          session.account,
        ),
      ),
      start,
    )
  }

  function detail({ submission: s, cleanupFailed }: Result) {
    preview = undefined
    const meta = s.metadata
    const controls = row(
      back(),
      action(tr("刷新"), async () => detail(await call<Result>("authorDetail", { submissionId: s.submissionId }))),
    )
    show(
      el("h3", "", states[s.status]),
      publicationInfo(meta),
      el("small", "", s.submissionId + " · " + new Date(s.updatedAt).toLocaleString(locale())),
      controls,
    )
    if (s.status === "approved")
      controls.before(el("p", "", tr("已批准的历史版本可能已被替换，请在「发现」中核对当前版本。")))
    for (const note of [s.review?.reason, s.withdrawal?.reason])
      if (note) controls.before(el("p", "", maskSecrets(note)))
    if (cleanupFailed) error.textContent = tr("投稿状态已确认，本机暂存清理失败。")
    if (s.status === "withdrawn") return
    const withdraw = button(tr("撤回投稿"), undefined, "danger")
    controls.append(withdraw)
    withdraw.onclick = () => {
      const reason = field(tr("撤回原因"))
      const yes = action(
        tr("确认撤回"),
        async () => {
          try {
            detail(
              await call<Result>("authorWithdraw", {
                submissionId: s.submissionId,
                sha256: meta.sha256,
                updatedAt: s.updatedAt,
                status: s.status,
                reason: reason.value.trim(),
                confirmed: true,
              }),
            )
          } catch (e) {
            show(
              el("h3", "", maskSecrets(meta.id + " · " + meta.version)),
              row(
                back(),
                action(tr("核对状态"), async () =>
                  detail(await call<Result>("authorDetail", { submissionId: s.submissionId })),
                ),
              ),
            )
            throw e
          }
        },
        "danger",
        true,
      )
      yes.disabled = true
      reason.oninput = () => {
        const redacted = maskSecrets(reason.value)
        if (redacted !== reason.value) {
          reason.value = redacted
          error.textContent = tr("已遮挡更多敏感内容，请重新核对。")
        }
        yes.disabled = !reason.value.trim()
      }
      const no = button(tr("取消"))
      no.onclick = () => detail({ submission: s })
      show(
        publicationInfo(meta),
        el(
          "p",
          "",
          s.status === "approved"
            ? tr("撤回会永久下架整个版本，原因将公开。已下载的副本仍可使用。")
            : tr("撤回后此条投稿无法恢复。"),
        ),
        reason,
        row(no, yes),
      )
      reason.focus()
    }
  }
  function review(plan: Plan, resume: boolean, goBack: () => void) {
    const id = plan.submissionId
    if (!resume) preview = id
    const submit = () =>
      void run(async () => {
        try {
          detail(
            await call<Result>(resume ? "authorResume" : "authorSubmit", {
              submissionId: id,
              rightsConfirmed: true,
            }),
          )
        } catch (e) {
          show(
            el("p", "", tr("请先核对原投稿状态，再决定是否继续。")),
            row(
              back(),
              action(tr("核对状态"), async () => detail(await call<Result>("authorDetail", { submissionId: id }))),
            ),
          )
          throw e
        }
      }, true)
    show(reviewPlan(plan, resume, submit, goBack))
  }

  function pending(plan: Plan) {
    const section = el("section", "ws-pending")
    const args = { submissionId: plan.submissionId }
    const resume = button(tr("继续投稿"))
    resume.onclick = () => review(plan, true, () => void run(home))
    const discard = button(tr("清除本机暂存"), undefined, "danger")
    discard.onclick = () => {
      const forget = action(
        tr("清除本机暂存"),
        async () => {
          await call("authorForget", args)
          await home()
        },
        "danger",
        true,
      )
      show(
        publicationInfo(plan.metadata),
        el("p", "", tr("仅清除本机的续传文件。服务器可能已收到投稿，清除后无法继续原请求。")),
        row(back(), forget),
      )
    }
    section.append(
      el("strong", "", tr("未完成的投稿")),
      el("div", "", maskSecrets(plan.metadata.id + " · " + plan.metadata.version)),
      row(
        action(tr("核对状态"), async () => detail(await call<Result>("authorDetail", args))),
        resume,
        discard,
      ),
    )
    return section
  }

  async function home() {
    session = await workshopCall<Session>("authorSession", {}, page.signal)
    if (!session.accountId) {
      signIn()
      return
    }
    const logout = action(tr("退出登录"), async () => {
      await call("authorLogout")
      await home()
    })
    const top = row(el("strong", "", "GitHub · " + session.login), action(tr("刷新"), home), logout)
    show(top)
    if (session.problem) content.append(el("p", "problem", explain(session.problem)))
    if (session.pending) content.append(pending(session.pending))
    const actions = el("div", "tool-row")
    const list = el("section", "ws-author-list")
    const filter = el("select")
    filter.setAttribute("aria-label", tr("投稿状态"))
    filter.add(new Option(tr("全部状态"), ""))
    for (const [v, label] of Object.entries(states)) filter.add(new Option(label, v))
    const more = button(tr("显示更多"))
    more.hidden = true
    content.append(actions, list, more)
    const seen = new Set<string>()
    async function load(cursor = "") {
      const result = await call<Listing>("authorList", { status: filter.value, cursor })
      if (!cursor) {
        list.replaceChildren()
        seen.clear()
      }
      actions.replaceChildren(filter)
      if (!session.pending && !session.problem) {
        const entries = library.filter(e => e.publishable && result.kinds.includes(e.kind))
        if (!result.uploads) actions.append(el("small", "", tr("工坊暂未开放投稿。")))
        else if (!entries.length) actions.append(el("small", "", tr("先从 ZIP 导入并安装自己的主题或桌宠。")))
        else {
          const start = button(tr("新投稿"), undefined, "primary")
          start.onclick = () => {
            const form = publicationForm(
              entries,
              session.login!,
              result,
              categories,
              args =>
                void run(async () => review(await call<Plan>("authorPrepare", args), false, () => show(form))),
              () => void run(home),
            )
            show(form)
          }
          actions.append(start)
        }
      }
      for (const s of result.entries) {
        if (seen.has(s.submissionId)) continue
        seen.add(s.submissionId)
        const b = action("", async () =>
          detail(await call<Result>("authorDetail", { submissionId: s.submissionId })),
        )
        const m = s.metadata
        b.append(
          el("span", "truncate", maskSecrets(locale() === "zh" ? m.title.zh : m.title.en)),
          el("strong", "", states[s.status]),
          el(
            "small",
            "",
            m.kind + " / " + m.id + " · " + m.version + " · " + new Date(s.createdAt).toLocaleString(locale()),
          ),
        )
        list.append(b)
      }
      if (!seen.size) list.append(el("p", "", tr("暂无投稿。")))
      more.hidden = !result.next
      more.onclick = () => void run(() => load(result.next))
    }
    filter.onchange = () => {
      list.replaceChildren()
      more.hidden = true
      void run(() => load())
    }
    await load()
  }
  dialog.showModal()
  void run(home)
}
