import { GitMerge, GitPullRequest, ExternalLink } from "lucide"
import {
  OpenCommunityLink,
  PullAccount,
  ReadPullRequest,
} from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type { PullRequestView } from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/models"
import type { Status } from "../../bindings/github.com/Swkings/dsh-Go/internal/pulls/models"
import { locale, tr, translatedLabels } from "../i18n"
import { maskSecrets } from "../privacy"
import { button, copyButton, el, icon, modal } from "../ui"
import { action, row } from "./common"
import { explain, workshopCall } from "./workshopModel"
import "./pullRequest.css"

const labels = translatedLabels({
  open: "待合并",
  draft: "草稿",
  closed: "已关闭",
  merged: "已合并",
  changes: "要求修改",
  required: "等待评审",
  approved: "已批准",
  none: "还没有人评审",
  ready: "可以合并",
  conflicts: "有冲突，要先解决",
  blocked: "被分支保护拦着",
  unknown: "GitHub 还在计算",
  failed: "失败",
  running: "进行中",
  cancelled: "已取消",
  passed: "已通过",
  skipped: "已跳过",
  "dsh/pull-workspace": "无法读取当前会话的 Git 工作区。",
  "not-found": "仓库不存在或当前账号没有访问权限。",
  unauthorized: "GitHub 授权已失效，请重新登录。",
  unavailable: "暂时连不上 GitHub。",
  "rate-limited": "GitHub 限流",
})

function external(title: string, url: string, problem: HTMLElement) {
  if (import.meta.env.MODE === "ohos")
    return row(
      el("span", "", title),
      copyButton(() => url),
    )
  const link = button(title, ExternalLink)
  link.onclick = async () => {
    try {
      await OpenCommunityLink(url)
    } catch {
      problem.textContent = tr("无法打开该链接。")
    }
  }
  return link
}

function details(pull: Status, problem: HTMLElement) {
  const block = el("section", "tool-list pr-details")
  const title = el("strong", "", pull.repo + " #" + pull.number + " · " + labels[pull.state])
  title.prepend(icon(pull.state === "merged" ? GitMerge : GitPullRequest))
  title.dataset.state = pull.state
  block.append(
    title,
    el("h3", "", maskSecrets(pull.title)),
    el("code", "", maskSecrets(pull.head + " → " + pull.base)),
  )
  if (pull.state === "open" || pull.state === "draft") {
    const merge = pull.merge === "behind" ? tr("落后于 {0}", maskSecrets(pull.base)) : labels[pull.merge!]
    const checks = pull.checks ?? []
    const passed = checks.filter(c => c.outcome === "passed").length
    const total = checks.filter(c => c.outcome !== "skipped").length
    block.append(
      row(el("strong", "", tr("评审")), el("span", "", labels[pull.review!])),
      row(el("strong", "", tr("能否合并")), el("span", "", merge)),
      row(
        el("strong", "", tr("检查")),
        el(
          "span",
          "",
          checks.length ? (total ? tr("CI {0}/{1}", passed, total) : tr("已跳过")) : tr("这个提交没有检查"),
        ),
      ),
    )
    const rest = el("details")
    const summary = el("summary")
    rest.append(summary)
    const visible = Math.max(3, checks.filter(c => c.outcome === "failed").length)
    checks.forEach((check, i) => {
      const state = el("span", "", labels[check.outcome])
      state.dataset.state = check.outcome
      const line = row(state, el("strong", "", maskSecrets(check.name)))
      if (check.url) line.append(external(new URL(check.url).hostname, check.url, problem))
      ;(i < visible ? block : rest).append(line)
    })
    if (checks.length > visible) {
      summary.textContent = tr("其余 {0} 项", checks.length - visible)
      block.append(rest)
    }
    if (pull.truncated) block.append(el("small", "muted", tr("只列出了前 100 项")))
  }
  const link = "https://github.com/" + pull.repo + "/pull/" + pull.number
  const label = import.meta.env.MODE === "ohos" ? tr("复制链接") : tr("在 GitHub 打开")
  block.append(row(external(label, link, problem)))
  return block
}

export function showPullRequest(id: string, signal: AbortSignal) {
  const dialog = modal("GitHub PR")
  dialog.className = "pull-request"
  const body = el("div", "tool-list")
  const message = el("p", "problem")
  message.setAttribute("role", "alert")
  const busy = el("small", "muted")
  busy.setAttribute("role", "status")
  dialog.append(body, message, busy)
  const page = new AbortController()
  let view: PullRequestView | undefined
  let flow = ""
  let timer: number | undefined
  let pending: ReturnType<typeof ReadPullRequest> | ReturnType<typeof PullAccount> | undefined

  function clearFlow() {
    clearTimeout(timer)
    if (flow) void PullAccount("cancel", flow, false).catch(() => {})
    flow = ""
  }
  dialog.addEventListener("close", () => {
    page.abort()
    void pending?.cancel()
    clearFlow()
  })
  signal.addEventListener("abort", () => dialog.close(), { once: true, signal: page.signal })
  document.addEventListener(
    "visibilitychange",
    () => {
      if (
        !document.hidden &&
        view?.result &&
        !flow &&
        !body.inert &&
        Date.now() >= (view.result.retryAt ?? 0)
      )
        void refresh(view.scope)
    },
    { signal: page.signal },
  )

  async function run(task: () => Promise<void>) {
    if (body.inert || !dialog.open) return
    clearTimeout(timer)
    body.inert = true
    message.textContent = ""
    busy.textContent = tr("正在加载…")
    try {
      await task()
    } catch (e) {
      if (!dialog.open) return
      clearFlow()
      const code = e instanceof Error ? e.message : String(e)
      message.textContent = labels[code] || explain(e)
      body.replaceChildren(action(tr("刷新"), () => refresh()))
      view = undefined
    } finally {
      pending = undefined
      busy.textContent = ""
      body.inert = false
    }
  }

  async function account(command: string, key = "", consent = false) {
    const call = PullAccount(command, key, consent)
    pending = call
    const result = await call
    if (!result) throw new Error("workshop_bad_response")
    return result
  }

  function startLogin() {
    return run(async () => {
      const login = await account("login", "", true)
      flow = login.flowId
      if (!dialog.open) {
        clearFlow()
        return
      }
      const poll = () =>
        run(async () => {
          const result = await account("poll", flow)
          if (!dialog.open) return
          if (result.wait) {
            timer = window.setTimeout(poll, result.wait)
            return
          }
          if (!result.ok) throw new Error("workshop_bad_response")
          flow = ""
          await load("")
        })
      body.replaceChildren(
        el("p", "", tr("在 github.com/login/device 输入下方代码，仅授权本次登录。")),
        el("strong", "pr-code", login.userCode),
        el("small", "muted", tr("{0} 到期", new Date(login.expiresAt).toLocaleTimeString(locale()))),
        row(
          action(tr("取消"), () => dialog.close()),
          action(
            tr("打开 GitHub 授权页"),
            async () => {
              try {
                await workshopCall("authorBrowser", {}, page.signal)
              } catch {
                message.textContent = tr("无法打开该链接。")
              }
            },
            "primary",
          ),
        ),
      )
      timer = window.setTimeout(poll, login.wait)
    })
  }

  function render(data: PullRequestView) {
    body.replaceChildren()
    if (data.repo) {
      body.append(el("strong", "", data.repo), el("code", "", data.branch))
      if ((data.bases?.length ?? 0) > 1) body.append(el("small", "muted", data.bases!.join(" · ")))
      if (!data.result) body.append(el("p", "", tr("查询会向 api.github.com 发送仓库和分支名称。")))
      if (data.result?.failure) {
        message.textContent = labels[data.result.failure]
        if (data.result.pull) message.textContent += " · " + tr("上次查询结果")
      }
      if (data.result?.retryAt)
        message.textContent +=
          " " + tr("{0} 后重试", new Date(data.result.retryAt).toLocaleTimeString(locale()))
      if (data.result?.pull) body.append(details(data.result.pull, message))
      else if (data.result && !data.result.failure) body.append(el("p", "", tr("此分支没有匹配的 PR。")))
      body.append(
        row(action(data.result ? tr("刷新") : tr("查询 GitHub"), () => refresh(data.scope), "primary")),
      )
    } else {
      body.append(
        el("p", "", tr("当前会话没有可查询的 GitHub 分支。")),
        row(action(tr("刷新"), () => refresh())),
      )
    }
    if (data.login) {
      const logout = () =>
        run(async () => {
          await account("logout", data.login)
          await load("")
        })
      body.append(row(el("small", "muted", "GitHub · @" + data.login), action(tr("退出登录"), logout)))
    } else if (data.canLogin && data.repo) {
      const auth = el("details")
      auth.append(
        el("summary", "", tr("登录 GitHub 查看 PR")),
        el(
          "p",
          "",
          tr(
            "GitHub 的 repo 授权包含写入权限。此处仅用于读取私有仓库的 PR、检查和评审。令牌保存在本机安全存储中，仅发送给 api.github.com。可在 GitHub 的 Settings › Applications 撤销。",
          ),
        ),
        action(tr("同意并登录 GitHub"), startLogin),
      )
      body.append(auth)
    }
  }

  async function load(scope: string) {
    const request = ReadPullRequest(id, scope)
    pending = request
    const data = await request
    if (!dialog.open) return
    const result = data.result
    if (
      result &&
      (result.failure === "rate-limited" || result.failure === "unavailable") &&
      data.scope === view?.scope
    )
      result.pull = view.result?.pull
    view = data
    render(data)
    if (!result || !data.scope) return
    const settled = result.pull && ["closed", "merged"].includes(result.pull.state)
    const delay = data.login && !settled ? 60000 : 300000
    timer = window.setTimeout(
      () => {
        if (!document.hidden) void refresh(data.scope)
      },
      Math.max(delay, (result.retryAt ?? 0) - Date.now() + 5000),
    )
  }

  function refresh(scope = "") {
    return run(() => load(scope))
  }
  dialog.showModal()
  void refresh()
}
