import { tr, locale } from "../i18n"
import { Bot } from "lucide"
import { agent } from "../api"
import { localAgent, type AgentTarget } from "./agentTarget"
import { el, errorText, modal } from "../ui"
import type { Tool, ToolContext } from "../shell"
import { action, card, confirmAction, field, row } from "./common"
import { agentChat } from "./agentChat"
import { customAgents, keysFor } from "./agentConfig"
import { loginFor } from "./agentLogin"
import { channels } from "./channels"
import type { Frame } from "./agentTranscript"
import "./agents.css"

function settings() {
  const dialog = modal(tr("Agent 主机设置"))
  const minutes = el("select")
  minutes.setAttribute("aria-label", tr("空闲回收"))
  for (const n of [0, 5, 10, 30, 60]) minutes.add(new Option(n ? tr("{0} 分钟", n) : tr("立即"), String(n)))
  const count = field(tr("会话数"), "number")
  count.min = "1"
  count.max = "16"
  const save = action(
    tr("保存"),
    async () => {
      if (!count.reportValidity()) return
      await agent("settings", { idleMinutes: Number(minutes.value), maxLive: Number(count.value) })
      dialog.close()
    },
    "primary",
  )
  save.disabled = true
  dialog.append(
    el("strong", "", tr("无人查看的空闲会话保留时间")),
    minutes,
    el("strong", "", tr("同时运行的会话数")),
    count,
    save,
  )
  dialog.showModal()
  void agent("settings")
    .then(data => {
      minutes.value = String(data.idleMinutes)
      count.value = String(data.maxLive)
      save.disabled = false
    })
    .catch(error => dialog.append(el("p", "problem", errorText(error))))
}

type Release = { id: string; hash: string }
type HostVersions = {
  current: Release
  previous?: Release
  bundled: Release
  running: string
  failed: string
  online: boolean
  available: boolean
  incomplete: boolean
  repairable: boolean
  restarting: boolean
}

function versions(onRestart: () => void) {
  const dialog = modal(tr("主机版本"))
  const summary = el("div", "tool-list")
  const detail = el("p", "", tr("正在检查本机主机…"))
  const refresh = action(tr("刷新"), () => read())
  const controls = row(refresh)
  let timer: number | undefined
  let pending = false

  async function read(confirmed?: Release, op: "host-update" | "host-repair" = "host-update") {
    window.clearTimeout(timer)
    refresh.disabled = true
    try {
      const state = confirmed
        ? await agent<HostVersions>(op, { id: confirmed.id, hash: confirmed.hash })
        : await agent<HostVersions>("host-status")
      if (!dialog.open) return
      const { current, previous, bundled, running, online, failed } = state
      const line = (label: string, release: Release) =>
        row(el("strong", "", label), el("span", "", release.id), el("code", "muted", release.hash))
      summary.replaceChildren(line(tr("随应用提供"), bundled))
      if (current.hash) summary.append(line(tr("本机安装"), current))
      if (previous) summary.append(line(tr("上一版本"), previous))
      controls.replaceChildren(refresh)
      if (state.available) {
        detail.textContent = tr("本机可升级到随应用提供的版本。")
        controls.prepend(
          action(
            tr("升级主机"),
            () =>
              confirmAction(
                tr("升级本机主机"),
                tr(
                  "安装 {0} 后，主机会在所有任务空闲时重启。其他设备会短暂断开，连续两次启动失败会自动退回上一版。",
                  bundled.id,
                ),
                () => read(current),
              ),
            "primary",
          ),
        )
      } else if (state.repairable) {
        detail.textContent = tr("本机主机缺少启动文件。随应用提供的文件与已安装版本一致。")
        controls.prepend(
          action(
            tr("修复主机"),
            () =>
              confirmAction(
                tr("修复本机主机"),
                tr("重新安装 {0} 的程序文件并启动主机。保留现有配置、会话和配对记录。", current.id),
                () => read(current, "host-repair"),
              ),
            "primary",
          ),
        )
      } else if (state.incomplete) {
        detail.textContent = tr("本机主机缺少启动文件，请通过原安装方式修复。")
      } else if (state.restarting || (pending && !online)) {
        pending = true
        detail.textContent = state.restarting ? tr("新版本已安装，等待主机空闲后重启。") : tr("主机正在切换版本…")
        timer = window.setTimeout(() => void read().catch(() => {}), 2000)
        return
      } else if (failed === bundled.hash) {
        detail.textContent = tr("内置版本启动失败，主机已退回上一版。此版本不会再次安装。")
      } else if (!online) detail.textContent = tr("主机尚未运行。")
      else if (!running) detail.textContent = tr("当前主机由外部启动，请通过原安装方式管理版本。")
      else if (running === bundled.hash) detail.textContent = tr("正在运行随应用提供的主机。")
      else if (running !== current.hash) detail.textContent = tr("正在运行其他版本，请等待版本切换后刷新。")
      else detail.textContent = tr("已保留当前安装的主机。")
      if ((pending || op === "host-repair") && online) onRestart()
      pending = false
    } catch (error) {
      detail.textContent = errorText(error)
      throw error
    } finally {
      refresh.disabled = false
    }
  }
  dialog.append(summary, detail, controls)
  dialog.addEventListener("close", () => window.clearTimeout(timer))
  dialog.showModal()
  void read().catch(() => {})
}

export const agents: Tool = {
  id: "agents",
  label: "Agent",
  icon: Bot,
  mount: (root, ctx) => mountAgents(root, ctx, localAgent),
}

export function mountAgents(root: HTMLElement, ctx: ToolContext, target: AgentTarget) {
  const { agent, onAgent, peer } = target
  let closed = false
  let chat: ReturnType<typeof agentChat> | undefined
  let opening: Frame[] | undefined
  let available: Frame[] = []
  const progress = new Map<string, HTMLElement>()
  const grid = el("div", "tool-grid")
  const active = el("div", "tool-list")
  const status = el("p", "muted")
  const refresh = action(tr("重新检测"), () => scan(true))
  const changed = async () => {
    if (!closed && !chat) await scan(false)
  }
  const head = row(el("h2", "", peer ? tr("远端 Agent · {0}", peer) : tr("本机 Agent")))
  if (!peer)
    head.append(
      action(tr("模型渠道"), () => channels(changed)),
      action(tr("自定义 ACP"), () => customAgents(changed)),
      action(tr("主机设置"), settings),
      action(tr("主机版本"), () =>
        versions(() => {
          if (!closed) void scan(false)
        }),
      ),
    )
  head.append(refresh)
  const list = el("div", "tool-list")
  list.append(head, status, active, grid)

  function leave(detach = true) {
    if (!chat || closed) return
    const { key } = chat
    chat.dispose()
    chat = undefined
    if (detach) void agent("detach", { key }).catch(error => ctx.notify(errorText(error)))
    root.replaceChildren(list)
    void scan(false)
  }

  function receive(data: Frame) {
    if (data.op === "install-progress") {
      const label = progress.get(data.backend)
      if (label) label.textContent = data.text || tr("安装中 · {0}", data.stage)
      return
    }
    if (data.op === "disconnected") {
      opening = undefined
      list.inert = false
      ctx.notify(tr("Agent 主机连接中断，重新打开会话可查看最新进度"))
      if (chat) {
        chat.dispose()
        chat = undefined
        root.replaceChildren(list)
      }
      status.textContent = tr("主机连接已断开")
      return
    }
    if (data.op !== "events" && data.op !== "closed") return
    if (opening) {
      opening.push(data)
      return
    }
    if (!chat || data.key !== chat.key) return
    if (data.op === "closed") leave(false)
    else if (data.instanceId === chat.instanceId) chat.apply(data)
  }
  const off = onAgent(receive)

  async function open(op: "attach" | "open", args: Frame, draft = "") {
    if (opening || closed) return
    // The webview may receive a push before the Wails promise for the
    // snapshot resolves. Apply those batches after the matching instance.
    const queued: Frame[] = []
    opening = queued
    const previous = chat
    list.inert = true
    status.textContent = tr("正在打开会话…")
    try {
      const snapshot = await agent(op, args)
      if (opening !== queued) return
      if (closed || previous !== chat) {
        await agent("detach", { key: snapshot.key })
        return
      }
      if (previous && (snapshot.key === previous.key || snapshot.backendId !== args.backend)) {
        if (snapshot.key !== previous.key) await agent("detach", { key: snapshot.key })
        throw new Error(tr("主机未返回所选 Agent 的新会话。"))
      }
      const handoff = (backend: string, text: string) =>
        open("open", { backend, target: { kind: "create", cwd: snapshot.cwd } }, text)
      previous?.dispose()
      chat = agentChat(root, snapshot, leave, target, { backends: available, handoff, draft })
      if (previous) {
        void agent("detach", { key: previous.key }).catch(error => ctx.notify(errorText(error)))
      }
    } catch (error) {
      status.textContent = errorText(error)
      throw error
    } finally {
      if (opening === queued) {
        list.inert = false
        opening = undefined
        queued.forEach(receive)
      }
    }
  }

  function start(backend: Frame) {
    const dialog = modal(tr("新建 {0} 会话", backend.label))
    const cwd = field(tr("主机工作目录（默认用户主目录）"))
    const create = action(
      tr("新建会话"),
      async () => {
        dialog.close()
        await open("open", { backend: backend.id, target: { kind: "create", cwd: cwd.value.trim() } })
      },
      "primary",
    )
    dialog.append(cwd, create)
    dialog.showModal()
    cwd.focus()
  }

  async function resume(backend: string) {
    const dialog = modal(tr("恢复会话"))
    const sessions = el("div", "tool-list agent-saved")
    const subtitle = el("p", "muted", tr("正在读取历史会话…"))
    dialog.append(subtitle, sessions)
    dialog.showModal()
    try {
      const data = await agent("sessions", { backend })
      subtitle.textContent = data.sessions.length ? tr("选择要恢复的会话") : tr("暂无可恢复的会话")
      for (const entry of data.sessions) {
        const b = action(entry.title || entry.id, async () => {
          dialog.close()
          await open("open", { backend, target: { kind: "resume", sessionId: entry.id, cwd: entry.cwd } })
        })
        if (entry.cwd) b.append(el("small", "muted", entry.cwd))
        sessions.append(b)
      }
    } catch (error) {
      subtitle.textContent = errorText(error)
    }
  }

  function install(backend: Frame) {
    const how = backend.install.kind === "npm-global" ? tr("通过 npm 全局安装 ") : tr("安装 ")
    confirmAction(tr("安装到本机"), how + backend.label + " " + backend.install.version + "？", async () => {
      const label = el("p", "muted", tr("正在安装 {0}…", backend.label))
      progress.set(backend.id, label)
      head.after(label)
      try {
        const result = await agent("install", { backend: backend.id })
        if (!result?.ok) throw new Error(result?.error?.code || tr("安装未通过主机验证"))
        ctx.notify(tr("{0} 安装完成", backend.label))
        if (!closed) await scan(true)
      } finally {
        label.remove()
        progress.delete(backend.id)
      }
    })
  }

  function renderBackend(backend: Frame) {
    const state =
      backend.status === "checking"
        ? tr("正在检测")
        : !backend.installed
          ? tr("未就绪")
          : backend.auth === "missing" && !backend.apiKey && !backend.activeChannel
            ? tr("需要登录")
            : tr("已安装")
    const panel = card(
      backend.label || backend.id,
      [state, backend.version, backend.kind === "acp" && "ACP"].filter(Boolean).join(" · "),
    )
    if (backend.hint) panel.append(el("p", "muted", backend.hint))
    if (!peer && backend.activeChannel)
      panel.append(el("small", "", tr("模型渠道 · {0}", backend.activeChannel.name)))
    const actions = row()
    if (backend.installed) {
      actions.append(action(tr("新建会话"), () => start(backend), "primary"))
      if (backend.resumable) actions.append(action(tr("恢复历史"), () => resume(backend.id)))
    }
    if (!peer && backend.install) actions.append(action(tr("安装"), () => install(backend)))
    if (!peer && ["claude", "codex", "acp:agy", "acp:pi"].includes(backend.id)) {
      if (backend.installed) actions.append(action(tr("账号登录"), () => loginFor(backend, changed)))
      actions.append(action(tr("API 密钥"), () => keysFor(backend, changed)))
    }
    if (actions.childElementCount) panel.append(actions)
    grid.append(panel)
  }

  async function scan(force: boolean) {
    refresh.disabled = true
    status.textContent = peer ? tr("正在检测配对电脑上的 Agent…") : tr("正在检测本机环境…")
    try {
      const { backends, live } = await agent("list", { lang: locale(), refresh: force })
      if (closed) return
      available = backends
      active.replaceChildren()
      grid.replaceChildren()
      status.textContent = tr(
        "{0} 个已安装 · {1} 个活跃会话",
        backends.filter((b: Frame) => b.installed).length,
        live.length,
      )
      for (const session of live) {
        const title = el("strong", "", session.title || session.backendId)
        const info = [session.backendId, session.cwd, session.status === "idle" ? tr("空闲") : tr("运行中")].join(
          " · ",
        )
        const resume = action(tr("继续"), () => open("attach", { key: session.key }))
        const close = action(
          tr("终止"),
          () =>
            confirmAction(tr("终止会话"), tr("会话进程和正在执行的任务都会结束。"), async () => {
              await agent("close", { key: session.key })
              await scan(false)
            }),
          "danger",
        )
        const item = row(title, el("span", "muted", info), resume, close)
        item.classList.add("tool-card")
        active.append(item)
      }
      backends.forEach(renderBackend)
    } catch (error) {
      const reason = errorText(error)
      status.textContent =
        !peer && reason.includes("host-incomplete")
          ? tr("本机主机缺少启动文件，请打开「主机版本」检查修复选项。")
          : reason
    } finally {
      refresh.disabled = false
    }
  }

  root.append(list)
  void scan(false)
  return () => {
    closed = true
    off()
    chat?.dispose()
    if (chat) void agent("detach", { key: chat.key }).catch(error => ctx.notify(errorText(error)))
  }
}
