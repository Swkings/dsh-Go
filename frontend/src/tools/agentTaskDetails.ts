import { tr } from "../i18n"
import { el } from "../ui"
import { action } from "./common"
import { showPreview, type Preview } from "./agentPreview"
import type { AgentTarget } from "./agentTarget"
import { visibleText, type Activity } from "./agentTasks"
import type { Frame } from "./agentTranscript"

type Page = Preview & { nextPage?: number }

export function taskDetails(root: HTMLElement, item: Activity, agent: AgentTarget["agent"], args?: Frame) {
  let busy = false
  let problem = ""
  let output = ""
  let page: Page | undefined
  let omitted = false

  const streamed = () => (item.type === "task" ? !!item.output : item.messages.size > 0)

  function render(older = false) {
    const previous = root.querySelector(".agent-log, pre")
    const top = previous?.scrollTop ?? 0
    const height = previous?.scrollHeight ?? 0
    const follow = !previous || height - previous.clientHeight - top < 50
    const live = streamed()
    root.replaceChildren()
    if (!live) {
      if (busy) root.append(el("small", "muted", tr("正在加载…")))
      else if (problem) root.append(el("span", "problem", problem), action(tr("重试"), load))
      else if (page?.nextPage) root.append(action(tr("加载更早消息"), load, "agent-task-older"))
      if ((busy || problem) && !page) return
    }
    if (item.type === "task") {
      const text = visibleText(item.output || output)
      if (text) root.append(el("strong", "", tr("最近的输出")), el("pre", "agent-task-output", text))
      else root.append(el("small", "muted", omitted ? tr("部分内容已隐藏。") : tr("暂无输出。")))
    } else {
      if (live) {
        const messages: Preview["messages"] = []
        for (const msg of item.messages.values()) {
          if (msg.role === "request") continue
          const text = visibleText(msg.text)
          if (text) messages.push({ role: msg.role, text })
        }
        showPreview(root, { messages, omitted: messages.length !== item.messages.size, hasEarlier: false }, true)
      } else showPreview(root, page ?? { messages: [], hasEarlier: false, omitted: false }, true)
    }
    const next = root.querySelector(".agent-log, pre")
    if (next) {
      if (older) next.scrollTop = Math.max(0, top + next.scrollHeight - height)
      else next.scrollTop = follow ? next.scrollHeight : top
    }
  }

  async function load() {
    if (!args || busy || streamed() || !root.isConnected) return
    const before = page?.nextPage
    busy = true
    problem = ""
    render()
    try {
      if (item.type === "task") {
        const result = await agent("task-output", args)
        output = result.text
        omitted = result.omitted
      } else {
        const older = await agent<Page>("subagent-history", before ? { ...args, before } : args)
        page = page
          ? { ...older, omitted: older.omitted || page.omitted, messages: [...older.messages, ...page.messages] }
          : older
      }
    } catch (error) {
      const code = error instanceof Error ? error.message : error
      problem =
        code === "agent-task/history-too-large"
          ? tr("本页记录过大，无法读取。")
          : code === "agent-task/stale"
            ? tr("任务已变更，请重新打开会话。")
            : tr("加载失败")
    } finally {
      busy = false
      if (root.isConnected && !streamed()) render(!!before && !problem)
    }
  }

  if (!streamed() && args) void load()
  else render()
  return () => {
    if (streamed()) render()
  }
}
