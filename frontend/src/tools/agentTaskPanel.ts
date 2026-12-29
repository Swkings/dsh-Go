import { tr, translatedLabels } from "../i18n"
import { button, el, modal } from "../ui"
import { action, confirmAction, row } from "./common"
import { taskDetails } from "./agentTaskDetails"
import { running, visibleText, type AgentTasks, type Activity } from "./agentTasks"
import type { AgentTarget } from "./agentTarget"
import type { Frame } from "./agentTranscript"

const states = translatedLabels({
  pending: "等待中",
  running: "运行中",
  completed: "已完成",
  failed: "失败",
  stopped: "已停止",
  cancelled: "已取消",
})
const status = (item: Activity) => states[item.status] || tr("未知状态")
const title = (item: Activity) =>
  visibleText(item.label) || visibleText(item.kind) || (item.type === "lane" ? tr("子代理") : tr("后台任务"))

export function agentTaskPanel(
  controls: HTMLElement,
  snapshot: Frame,
  { agent, peer }: AgentTarget,
  state: AgentTasks,
) {
  const { key, instanceId, taskScope, capabilities: caps } = snapshot
  const local = !peer && caps.scopedTasks === 1 && key && instanceId && taskScope
  let disposed = false
  let dialog: HTMLDialogElement | undefined
  let confirmation: HTMLDialogElement | undefined
  let active: Activity | undefined
  let updateDetail: (() => void) | undefined
  const stopping = new WeakMap<Activity, string>()
  const body = el("section", "tool-list")
  const entry = button("", undefined, "agent-task-list")
  let listed: { item: Activity; label: string; status: string }[] = []
  let version = -1

  function reset() {
    confirmation?.close()
    confirmation = undefined
    active = undefined
    listed = []
    updateDetail = undefined
  }

  function list() {
    reset()
    body.className = "tool-list agent-saved"
    body.replaceChildren()
    const jobs = state.jobsInOrder,
      tree = state.laneTree
    function add(item: Activity, depth = 0) {
      const control = button("", undefined, item.type === "task" ? "agent-task-row" : "agent-lane-row")
      listed.push({ item, label: item.label, status: item.status })
      control.append(el("span", "", title(item)), el("small", "muted", status(item)))
      if (depth) control.style.marginInlineStart = depth * 0.9 + "rem"
      control.onclick = () => {
        if (dialog?.open && state.current(item)) details(item)
      }
      body.append(control)
    }
    if (jobs.length) body.append(el("strong", "", tr("后台任务")))
    for (const job of jobs) add(job)
    if (tree.length) body.append(el("strong", "", tr("子代理")))
    for (const { lane, depth } of tree) add(lane, depth)
  }

  function details(item: Activity) {
    active = item
    const lane = item.type === "lane"
    const allowed = local && item.id && item.revision && (lane ? caps.subagents : caps.tasks)
    const args = {
      key,
      instanceId,
      taskScope,
      taskRevision: item.revision,
      ...(lane ? { agentId: item.id } : { taskId: item.id }),
    }
    const head = el("h3")
    const facts = el("div", "muted")
    const summary = el("p", "plain")
    const output = el("div", "tool-list")
    const feedback = el("small", "muted")
    const stop = button(tr("停止"), undefined, "agent-task-stop danger")
    const back = action(tr("返回列表"), list)
    const current = () => !!dialog?.open && active === item && state.current(item)
    body.className = "tool-list agent-task-details"
    body.replaceChildren(row(back, stop), head, facts, summary, feedback, output)
    const updateOutput = taskDetails(
      output,
      item,
      agent,
      allowed && (!lane || caps.subagentHistory) ? args : undefined,
    )

    function update() {
      const live = running(item)
      if (!live) confirmation?.close()
      head.textContent = title(item)
      const details = [status(item), visibleText(item.kind)]
      if (item.type === "lane") {
        details.push(visibleText(item.model), visibleText(item.lastTool))
        if (item.tools != null) details.push(tr("工具调用") + " " + item.tools)
        if (item.tokens != null) details.push(tr("总 Token 数") + " " + item.tokens)
        if (item.duration != null) details.push((item.duration / 1000).toFixed(1) + " s")
      }
      if (!allowed) details.push(tr("只读"))
      facts.textContent = details.filter(Boolean).join(" · ")
      summary.textContent = [visibleText(item.summary), item.type === "task" ? visibleText(item.error) : ""]
        .filter(Boolean)
        .join("\n")
      stop.hidden = !allowed || !live
      stop.disabled = stopping.has(item)
      feedback.textContent = live ? stopping.get(item) || "" : ""
    }
    update()
    updateDetail = () => {
      update()
      updateOutput()
    }
    back.focus()
    stop.onclick = () => {
      if (!allowed || !current() || !running(item) || stopping.has(item)) return
      const decision = confirmAction(lane ? tr("停止子代理？") : tr("停止后台任务？"), title(item), async () => {
        if (!decision.open || !current() || !running(item) || stopping.has(item)) return
        decision.close()
        stopping.set(item, tr("正在停止…"))
        update()
        try {
          const result = await agent(lane ? "subagent-stop" : "task-stop", args)
          if (result.stopped === false) stopping.set(item, tr("主机未接受停止请求。请重新打开会话核对状态。"))
          else
            stopping.set(
              item,
              result.stopped === true
                ? tr("已请求停止，等待主机确认")
                : tr("无法确认任务是否已停止，请重新打开会话核对状态。"),
            )
        } catch {
          stopping.set(item, tr("无法确认任务是否已停止，请重新打开会话核对状态。"))
        }
        if (current()) updateDetail?.()
      })
      confirmation = decision
    }
  }

  entry.onclick = () => {
    if (disposed || dialog?.open) return
    const panel = modal(tr("后台任务与子代理"))
    dialog = panel
    panel.className = "agent-history agent-activities"
    panel.append(body)
    list()
    panel.addEventListener("close", () => {
      if (dialog === panel) {
        reset()
        dialog = undefined
      }
    })
    panel.showModal()
  }

  function refresh() {
    if (disposed || version === state.version) return
    version = state.version
    const items: Activity[] = [...state.jobsInOrder, ...state.laneTree.map(v => v.lane)]
    if (!items.length) {
      entry.remove()
      dialog?.close()
      return
    }
    if (!entry.parentNode) controls.append(entry)
    entry.textContent = tr("任务与子代理 · 运行中 {0}/{1}", items.filter(running).length, items.length)
    if (!dialog?.open) return
    if (active && state.current(active)) updateDetail?.()
    // Streaming output shouldn't replace a focused list button.
    else if (
      items.length !== listed.length ||
      listed.some(
        ({ item, label, status }, i) => items[i] !== item || label !== item.label || status !== item.status,
      )
    )
      list()
  }

  return {
    refresh,
    dispose() {
      disposed = true
      reset()
      dialog?.close()
    },
  }
}
