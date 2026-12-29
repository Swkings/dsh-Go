import { api, subscribe, type Session } from "../api"
import { tr } from "../i18n"
import { maskSecrets } from "../privacy"
import type { ToolContext } from "../shell"
import { button, el, modal } from "../ui"
import { card, row } from "./common"

interface Skill {
  name: string
  description: string
  modelInvocable: boolean
  whenToUse?: string
  path?: string
}

type Context = Pick<ToolContext, "workspaces" | "selectedWorkspace" | "sessionID" | "useSkill">

function projectFor(ctx: Context, session: string, path?: string) {
  if (!path) return
  for (const space of ctx.workspaces.spaces.values()) {
    if (!space.path || !space.sessionIds.includes(session)) continue
    const root = space.path.replaceAll("\\", "/").replace(/\/$/, "") + "/"
    if (path.replaceAll("\\", "/").startsWith(root)) return space
  }
}

function details(ctx: Context, session: Session, skill: Skill, connection: string) {
  const useSkill = ctx.useSkill
  const dialog = modal("/" + skill.name)
  if (skill.description) dialog.append(el("p", "", maskSecrets(skill.description)))
  if (skill.whenToUse?.trim()) dialog.append(el("p", "", tr("适用：{0}", maskSecrets(skill.whenToUse.trim()))))
  if (skill.path) dialog.append(el("code", "", maskSecrets(skill.path)))
  const project = projectFor(ctx, session.sessionId, skill.path)
  if (project)
    dialog.append(el("p", "muted", tr("新对话将使用工作区「{0}」。", maskSecrets(project.title || project.path))))
  const actions = row()
  const subagent = session.origin === "subagent"
  const problem = el("p", "problem")
  problem.setAttribute("role", "alert")
  function add(label: string, here: boolean) {
    const apply = button(label, undefined, here || subagent ? "primary" : "")
    apply.onclick = async () => {
      actions.inert = true
      try {
        const current = await api.promptConnection()
        if (!dialog.open) return
        if (connection !== current) {
          problem.textContent = tr("没能读取技能")
          return
        }
        if (!here && projectFor(ctx, session.sessionId, skill.path)?.workspaceId !== project?.workspaceId) {
          problem.textContent = tr("目标工作区已移除，请重新选择。")
          return
        }
        if (!here && !ctx.selectedWorkspace?.()) {
          problem.textContent = tr("正在同步工作区…")
          return
        }
        dialog.close()
        useSkill?.(skill.name, here ? session.sessionId : "", here ? undefined : project?.workspaceId)
      } catch {
        problem.textContent = tr("没能读取技能")
      } finally {
        actions.inert = false
      }
    }
    actions.append(apply)
  }
  if (useSkill) {
    add(tr("新对话里用"), false)
    if (!subagent) add(tr("在对话里用"), true)
  }
  dialog.append(problem, actions)
  dialog.showModal()
  return dialog
}

export function mountSkills(root: HTMLElement, ctx: Context) {
  const select = el("select")
  select.setAttribute("aria-label", tr("选择会话"))
  const refresh = button(tr("刷新"))
  const list = el("div", "tool-grid")
  const status = el("p", "muted")
  status.setAttribute("role", "status")
  root.append(
    row(el("h2", "", tr("会话技能")), select, refresh),
    el("small", "muted", tr("输入 /技能名 调用")),
    status,
    list,
  )
  let generation = 0
  let stop: (() => void) | undefined
  let dialog: HTMLDialogElement | undefined

  function clear() {
    dialog?.close()
    list.replaceChildren()
  }

  function reset() {
    generation++
    stop?.()
    stop = undefined
    clear()
    status.className = "muted"
    status.textContent = tr("正在读取…")
    return generation
  }

  function failed() {
    clear()
    status.className = "problem"
    status.textContent = tr("没能读取技能")
  }

  function watch(session: Session | undefined, connection: string) {
    const owner = reset()
    if (!session) {
      status.textContent = ""
      return
    }
    stop = subscribe<Skill[]>(
      "skills",
      { connection, sessionId: session.sessionId },
      skills => {
        if (owner !== generation) return
        clear()
        status.textContent = skills.length
          ? tr("来自项目和 ~/.dsh 下的 skills 目录")
          : tr("此会话没有可用技能") + " · " + tr("放进 .dsh/skills 的技能会出现在这里")
        for (const skill of skills) {
          const item = card("/" + skill.name, maskSecrets(skill.description))
          const view = button(tr("详情"))
          view.setAttribute("aria-label", "/" + skill.name + " · " + tr("详情"))
          view.onclick = () => {
            if (owner === generation && list.contains(item)) dialog = details(ctx, session, skill, connection)
          }
          if (!skill.modelInvocable) item.querySelector("h3")!.append(el("small", "muted", " · " + tr("仅手动")))
          item.append(view)
          list.append(item)
        }
      },
      () => {
        if (owner === generation) failed()
      },
    )
  }

  async function load() {
    const owner = reset()
    refresh.disabled = select.disabled = true
    const id = select.options.length ? select.value : ctx.sessionID
    try {
      const connection = await api.promptConnection()
      if (owner !== generation) return
      const sessions = await api.sessions()
      if (owner !== generation) return
      const current = await api.promptConnection()
      if (current !== connection) throw new Error()
      if (owner !== generation) return
      select.replaceChildren(new Option(sessions.length ? tr("选择会话") : tr("请先创建会话"), ""))
      for (const s of sessions)
        select.add(
          new Option(maskSecrets(s.title || s.cwd || tr("未命名对话")), s.sessionId, false, s.sessionId === id),
        )
      const choose = () =>
        watch(
          sessions.find(s => s.sessionId === select.value),
          connection,
        )
      select.onchange = choose
      select.disabled = !sessions.length
      refresh.disabled = false
      choose()
    } catch {
      if (owner !== generation) return
      refresh.disabled = false
      failed()
    }
  }
  refresh.onclick = load
  void load()
  return reset
}
