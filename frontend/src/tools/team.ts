import { tr, locale } from "../i18n"
import { UsersRound } from "lucide"
import * as service from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type { TeamBoard, TeamTask } from "../../bindings/github.com/Swkings/dsh-Go/internal/dsh/models"
import { api, subscribe, type Session } from "../api"
import type { Tool, ToolContext } from "../shell"
import { el, errorText, modal } from "../ui"
import { action, card, row } from "./common"

const teamBundle = "@deepseek-ai/dsh-experimental-agent-team-profile"

function taskCard(task: TeamTask, ctx: ToolContext) {
  const phase =
    task.status === "completed"
      ? tr("已完成")
      : task.status === "in_progress"
        ? tr("进行中")
        : task.ready
          ? tr("可领取")
          : tr("等待中")
  const title = task.subject || task.id
  const panel = card(title, [phase, task.id, task.ownerName || task.ownerId].filter(Boolean).join(" · "))
  if (task.description) panel.append(el("p", "", task.description))
  if (task.blockedBy?.length) panel.append(el("p", "muted", tr("依赖 {0}", task.blockedBy.join("、"))))
  if (task.writeScopes?.length) panel.append(el("p", "muted", tr("写入范围 {0}", task.writeScopes.join("、"))))
  for (const warning of task.writeScopeWarnings ?? []) panel.append(el("p", "problem", warning))
  if (task.ownerId) panel.append(action(tr("打开负责人会话"), () => ctx.openSession(task.ownerId)))
  return panel
}

function messages(board: TeamBoard) {
  const dialog = modal(tr("最近团队消息"))
  const list = el("div", "tool-list")
  const names = new Map(board.members?.map(m => [m.id, m.name || m.id]))
  const name = (id: string) => names.get(id) || id
  let request: ReturnType<typeof service.TeamInbox> | undefined
  async function read() {
    list.replaceChildren(el("p", "muted", tr("正在读取成员的收件记录…")))
    try {
      request = service.TeamInbox(board.rootId)
      const inbox = await request
      list.replaceChildren()
      if (inbox.unreadable?.length)
        list.append(el("p", "problem", tr("无法读取 {0}", inbox.unreadable.map(name).join("、"))))
      for (const message of inbox.messages ?? []) {
        const item = card(
          (message.senderName || name(message.senderId)) + " → " + name(message.recipientId),
          new Date(message.time).toLocaleString(locale()),
        )
        item.append(el("p", "", message.text))
        list.append(item)
      }
      if (!list.children.length) list.append(el("p", "muted", tr("还没有团队消息")))
    } catch (e) {
      list.replaceChildren(el("p", "problem", errorText(e)))
    } finally {
      request = undefined
    }
  }
  const reload = action(tr("刷新"), read)
  dialog.append(row(el("small", "muted", tr("从每名成员最近 200 条记录中读取")), reload), list)
  dialog.addEventListener("close", () => void request?.cancel(), { once: true })
  dialog.showModal()
  reload.click()
  return dialog
}

export const team: Tool = {
  id: "team",
  get label() {
    return tr("会话团队")
  },
  icon: UsersRound,
  requiresConnection: true,
  mount(root, ctx) {
    const select = el("select")
    select.setAttribute("aria-label", tr("主会话"))
    const notice = el("p", "problem")
    const content = el("div", "tool-list")
    const reload = action(tr("刷新"), load)
    root.append(row(select, reload), notice, content)
    let stop: (() => void) | undefined
    let inbox: HTMLDialogElement | undefined
    let generation = 0
    let switching = false
    let sessions = new Map<string, Session>()

    async function toggle(id: string, enabled: boolean) {
      if (switching) return
      const current = generation
      switching = select.disabled = reload.disabled = true
      notice.textContent = ""
      try {
        await service.SetTeamEnabled(id, enabled)
        if (current === generation) await load()
      } catch (e) {
        if (current === generation)
          notice.textContent = errorText(e).includes("agentTeams/unavailable")
            ? tr("此主机不支持切换会话团队模式")
            : errorText(e)
      } finally {
        switching = select.disabled = reload.disabled = false
      }
    }

    function draw(board: TeamBoard | null) {
      content.replaceChildren()
      if (!board) {
        const missing = card(tr("没有团队任务板"), tr("旧版主机可以在插件管理中检查团队组件。"))
        missing.append(
          el("pre", "", teamBundle),
          action(tr("管理插件"), () => ctx.open("plugins")),
        )
        content.append(missing)
        return
      }
      const open = action(tr("打开主会话"), () => ctx.openSession(board.rootId))
      const enabled = board.enabled
      const header = row(el("h3", "", enabled === false ? tr("团队模式已关闭") : tr("会话团队")), open)
      content.append(header)
      if (enabled !== null) {
        header.append(
          action(
            enabled ? tr("关闭团队模式") : tr("开启团队模式"),
            () => toggle(board.rootId, !enabled),
            enabled ? "" : "primary",
          ),
        )
        content.append(
          el("p", "muted", tr("团队模式允许主会话委派任务。关闭模式会保留已有任务和正在运行的成员。")),
        )
      }
      if (board.failure) content.append(el("p", "problem", tr("部分团队记录无法读取 · {0}", board.failure)))
      if (enabled === false) return
      const roster = board.members ?? []
      content.append(
        row(
          el("h3", "", tr("成员 · {0}", roster.length)),
          action(tr("团队消息"), () => {
            inbox = messages(board)
          }),
        ),
      )
      const members = el("div", "tool-grid")
      for (const member of roster) {
        const session = sessions.get(member.id)
        const state =
          member.phase === "failed"
            ? tr("失败")
            : member.phase === "provisioning"
              ? tr("准备中")
              : session?.running
                ? tr("运行中")
                : tr("待命")
        const label = member.id === board.rootId ? tr("主会话") : member.name || member.id
        const panel = card(label, [state, session?.title].filter(Boolean).join(" · "))
        if (member.error) panel.append(el("p", "problem", member.error))
        if (member.id !== board.rootId) panel.append(action(tr("打开成员会话"), () => ctx.openSession(member.id)))
        members.append(panel)
      }
      content.append(members)
      const tasks = board.tasks ?? []
      const completed = tasks.filter(task => task.status === "completed").length
      content.append(el("h3", "", tr("任务板 · 已完成 {0} / {1}", completed, tasks.length)))
      if (!tasks.length) content.append(el("p", "muted", tr("回到主会话，让主代理为团队分配任务。")))
      for (const task of tasks) content.append(taskCard(task, ctx))
    }

    async function choose() {
      const id = select.value
      const current = ++generation
      stop?.()
      notice.textContent = ""
      content.replaceChildren(el("p", "muted", tr("正在读取团队…")))
      try {
        const seed = await service.TeamBoard(id)
        if (current !== generation) return
        draw(seed)
        stop = subscribe<TeamBoard | null>(
          "team",
          { rootSessionId: id },
          board => {
            if (current === generation) draw(board)
          },
          message => {
            if (current === generation) notice.textContent = tr("实时更新中断，请刷新 · {0}", message)
          },
        )
      } catch (e) {
        if (current === generation) content.replaceChildren(el("p", "problem", errorText(e)))
      }
    }

    async function load() {
      const current = ++generation
      stop?.()
      stop = undefined
      select.disabled = true
      content.replaceChildren(el("p", "muted", tr("正在读取主会话…")))
      try {
        const all = await api.sessions()
        if (current !== generation) return
        sessions = new Map(all.map(item => [item.sessionId, item]))
        const previous = select.value
        select.replaceChildren()
        for (const item of all) {
          if (item.origin !== "subagent")
            select.add(new Option(item.title || item.cwd || item.sessionId, item.sessionId))
        }
        if (!select.length) {
          content.replaceChildren(el("p", "muted", tr("请先创建一个主会话")))
          return
        }
        if (previous && sessions.has(previous)) select.value = previous
        select.disabled = false
        await choose()
      } catch (e) {
        if (current === generation) content.replaceChildren(el("p", "problem", errorText(e)))
      }
    }
    select.onchange = () => void choose()
    void load()
    return () => {
      generation++
      stop?.()
      inbox?.close()
    }
  },
}
