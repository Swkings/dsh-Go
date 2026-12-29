import { tr } from "../i18n"
import { hostTerminalButton } from "./terminal"
import type { AgentTarget } from "./agentTarget"
import { chatSuggestions } from "../chatSuggestions"
import { Composer, Draft } from "../composer"
import { button, el, errorText, markdown, notify } from "../ui"
import { action, confirmAction, field, rename, row } from "./common"
import { AgentTranscript, type Frame } from "./agentTranscript"
import { agentTaskPanel } from "./agentTaskPanel"
import { agentTransfer, type Transfer } from "./agentTransfer"
import { agentFiles, agentInput } from "./agentFiles"
import { agentImageLimits, fitAgentImages, type AgentImage } from "./agentImages"

function approval(key: string, event: Frame, agent: AgentTarget["agent"]) {
  const req = event.request
  const decision = event.type === "permission.request"
  const panel = el("section", "tool-card agent-ask")
  const head = req.title || req.toolName || (decision ? tr("请求执行权限") : tr("需要你的回答"))
  panel.append(el("strong", "", head))
  const detail =
    req.command ||
    req.description ||
    req.reason ||
    req.blockedPath ||
    (req.input && JSON.stringify(req.input, null, 2))
  if (detail) panel.append(el("pre", "", detail))
  const status = el("p", "problem")
  const controls = row()
  const args = { key, requestId: req.requestId }
  function reply(label: string, value: () => Frame, style = "") {
    const send = button(label, undefined, style)
    send.onclick = async () => {
      const all = controls.querySelectorAll("button")
      all.forEach(b => (b.disabled = true))
      try {
        const result = await agent(decision ? "permission" : "question", { ...args, ...value() })
        status.textContent = result?.already ? tr("已在其他设备处理") : tr("等待主机确认…")
      } catch (error) {
        status.textContent = errorText(error)
        all.forEach(b => (b.disabled = false))
      }
    }
    controls.append(send)
  }
  if (decision) {
    reply(tr("拒绝"), () => ({ decision: { kind: "reject" } }))
    reply(tr("仅允许一次"), () => ({ decision: { kind: "allow-once" } }), "primary")
  } else {
    const answers = (req.questions as Frame[]).map(q => {
      const group = el("fieldset")
      group.append(el("legend", "", q.question || q.header))
      if (q.detail) group.append(el("p", "muted", q.detail))
      const choices = (q.options ?? []).map((item: Frame) => {
        const option = field(item.label, q.multiSelect ? "checkbox" : "radio", item.label)
        option.name = q.id
        const l = el("label", "tool-row")
        l.append(option, item.label)
        group.append(l)
        return option
      }) as HTMLInputElement[]
      const input = field(tr("输入回答"), q.secret || q.purpose === "auth" ? "password" : "text")
      if (!q.hideCustomInput || !choices.length) group.append(input)
      panel.append(group)
      return () => ({
        id: q.id,
        selected: choices.filter(c => c.checked).map(c => c.value),
        custom: input.value || undefined,
      })
    })
    reply(tr("拒绝回答"), () => ({ answers: null }))
    reply(
      tr("提交回答"),
      () => {
        const values = answers.map(read => read())
        if (values.some(v => !v.custom && !v.selected.length)) throw new Error(tr("请回答全部问题"))
        return { answers: { answers: values } }
      },
      "primary",
    )
  }
  panel.append(status, controls)
  return panel
}

export function agentChat(
  root: HTMLElement,
  snapshot: Frame,
  leave: () => void,
  target: AgentTarget,
  transfer: Transfer,
) {
  const { agent, peer } = target
  const { key, capabilities: caps } = snapshot
  const state = new AgentTranscript()
  const title = el("h2")
  const status = el("p", "muted")
  const controls = row()
  const tasks = agentTaskPanel(controls, snapshot, target, state.tasks)
  const log = el("div", "agent-log")
  log.setAttribute("role", "log")
  const requests = el("div", "tool-list")
  const nodes = new Map<string, HTMLElement>()
  const pending = new Map<string, HTMLElement>()
  const close = action(
    tr("终止会话"),
    () =>
      confirmAction(tr("终止会话"), tr("这会关闭主机上的会话进程，包括正在进行的回合。"), async () => {
        await agent("close", { key })
        leave()
      }),
    "danger",
  )
  const top = row(action(tr("返回列表"), leave), title, close)
  if (peer) top.prepend(el("span", "muted", tr("远端 · {0}", peer)))
  const closeTerminal = peer ? undefined : hostTerminalButton(top, { cwd: snapshot.cwd })
  const files = agentFiles(snapshot, target)
  const limits = agentImageLimits(caps.images)
  let disposed = false
  let prepared: { id: string; images: AgentImage[]; placement: string } | undefined
  const composer = new Composer(
    async draft => {
      const id = draft.requestID
      // Both placement and the exact encoded bytes enter the host fingerprint.
      if (prepared?.id !== id) prepared = undefined
      if (draft.images.length && !prepared) {
        const images = await fitAgentImages(draft.images, limits)
        if (disposed || draft.requestID !== id)
          throw new Error(tr("Agent 会话连接已变更，请重新打开会话并核对消息。"))
        prepared = { id, images, placement: state.target ? "followup" : "turn" }
      }
      const placement = prepared?.placement ?? (state.target ? "followup" : "turn")
      const input = { text: draft.text, clientMessageId: id, images: prepared?.images }
      if (draft.files.length) {
        if (!files) throw new Error(tr("当前会话不支持发送普通文件。"))
        await files.send(draft, placement, input.images)
      } else {
        const result = await agent("submit", { key, input, placement })
        if (!result?.accepted) {
          if (result?.dropped === true) draft.requestID = ""
          throw new Error(result?.reason || tr("主机未确认接收消息"))
        }
      }
      prepared = undefined
    },
    async () => {
      if (!state.target) return
      const result = await agent("cancel", { key, target: state.target })
      notify(result.outcome === "skipped" ? tr("原回合已结束") : tr("等待回合结束…"))
    },
    {
      images: !!limits,
      fileActions: files?.actions,
      placeholder: tr("给 {0} 发送消息…", snapshot.backendId),
    },
  )

  function options(label: string, op: string, current: string, choices?: Frame[]) {
    if (!choices?.length) return
    const list = el("select")
    list.setAttribute("aria-label", label)
    for (const item of choices) list.add(new Option(item.label || item.id, item.id))
    if (!choices.some(v => v.id === current)) list.add(new Option(current || label, current || ""))
    list.value = current || ""
    list.onchange = async () => {
      const choice = list.value
      if (choice === "" && op !== "effort") {
        list.value = current
        return
      }
      list.disabled = true
      try {
        await agent(op, { key, [op]: choice || null })
        current = choice
      } catch (error) {
        list.value = current
        notify(errorText(error))
      } finally {
        list.disabled = false
      }
    }
    controls.append(list)
  }
  options(tr("模型"), "model", caps.models?.current, caps.models?.options)
  options(tr("推理强度"), "effort", caps.effort?.current, caps.effort?.levels)
  if (caps.compact) controls.append(action(tr("压缩上下文"), () => agent("compact", { key })))
  if (caps.rename)
    controls.append(
      action(tr("重命名"), () =>
        rename(tr("会话名称"), state.title, async title => {
          await agent("rename", { key, title })
        }),
      ),
    )
  const draft = new Draft()
  draft.text = transfer.draft
  const stopTransfer = agentTransfer(controls, snapshot, target, transfer, draft)
  let suggestions: HTMLFieldSetElement | undefined
  const dispose = () => {
    disposed = true
    suggestions?.remove()
    composer.leaveEditor()
    prepared = undefined
    files?.dispose()
    closeTerminal?.()
    stopTransfer()
    tasks.dispose()
  }
  const pane = el("div", "agent-chat")
  pane.append(top, status, controls, log, requests, composer.root)
  root.replaceChildren(pane)
  composer.fill(draft, false)
  composer.focus()

  function apply(frame: Frame) {
    const follow = log.scrollHeight - log.clientHeight - log.scrollTop < 50
    const previousTurn = state.target?.turnToken
    const changed = state.apply(frame)
    const empty = !state.messages.size && !state.target && !state.requests.size && !state.queued
    if (empty && !suggestions) {
      suggestions = chatSuggestions("agent", text => composer.restoreText(text))
      log.before(suggestions)
    } else if (!empty && suggestions) {
      suggestions.remove()
      suggestions = undefined
    }
    tasks.refresh()
    title.textContent = state.title || snapshot.backendId
    composer.running(!!state.target, state.target?.turnToken !== previousTurn)
    const info = [state.target ? tr("运行中") : tr("空闲"), state.model, snapshot.cwd]
    if (state.queued) info.push(tr("排队中 {0}", state.queued))
    if (frame.cost) info.push(frame.cost.currency + " " + frame.cost.amount)
    status.textContent = info.filter(Boolean).join(" · ")
    for (const id of changed) {
      const item = state.messages.get(id)!
      const node = nodes.get(id) ?? el("article", "agent-message " + item.role)
      if (!nodes.has(id)) {
        nodes.set(id, node)
        log.append(node)
      }
      const expanded = !!node.querySelector("details[open]")
      node.replaceChildren()
      if (item.role === "tool") {
        const details = el("details")
        details.open = expanded
        details.append(el("summary", "", item.title || tr("工具")), el("pre", "", item.text))
        node.append(details)
        continue
      }
      if (item.reasoning) {
        const detail = el("details")
        detail.open = expanded
        detail.append(el("summary", "", tr("思考过程")), el("p", "plain", item.reasoning))
        node.append(detail)
      }
      if (item.text) {
        if (item.role === "user") {
          agentInput(node, item.text)
          continue
        }
        node.append(item.role === "assistant" && !item.draft ? markdown(item.text) : el("p", "plain", item.text))
      }
    }
    for (const [id, node] of pending) {
      if (!state.requests.has(id)) {
        node.remove()
        pending.delete(id)
      }
    }
    for (const [id, ask] of state.requests) {
      if (pending.has(id)) continue
      const panel = approval(key, ask, agent)
      pending.set(id, panel)
      requests.append(panel)
    }
    if (follow) log.scrollTop = log.scrollHeight
  }
  apply(snapshot)
  return { key, instanceId: snapshot.instanceId, apply, dispose }
}
