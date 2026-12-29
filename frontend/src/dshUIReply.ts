import { invalid, items, object, text, type Data } from "./dshUIFields"
import { flatLabel, replyText, type UIReply } from "./dshUIReplyText"
import { tr } from "./i18n"
import { maskSecrets } from "./privacy"
import { button, el } from "./ui"
import "./dshUIReply.css"

export type ReplyState = {
  mode: "readonly" | "expired" | "busy" | "live" | "sending" | "answered" | "failed"
  reply?: UIReply
  send?: (text: string) => void
}
const captions = {
  failed: "未能确认回复，请先核对当前对话。",
  readonly: "只读",
  expired: "已过期",
  answered: "已回复",
  busy: "当前暂时无法回复",
  sending: "发送中",
} as const

export type ReplyControl = { update: (state: ReplyState) => boolean }
const readers = new WeakMap<Element, ReplyControl>()
const states = new WeakMap<Element, ReplyState>()

export function bindReply(view: HTMLElement, control: ReplyControl) {
  view.classList.add("dsh-ui-reply")
  readers.set(view, control)
  control.update({ mode: "readonly" })
}

export function refreshReplyCard(card: Element) {
  const state = states.get(card)
  if (!state) return
  const title = flatLabel(card.querySelector(":scope > .dsh-ui-title")?.textContent || "")
  let done = !!(title && state.reply?.title && title !== state.reply.title)
  for (const view of card.querySelectorAll(".dsh-ui-reply")) {
    const control = readers.get(view)!
    if (done) control.update({ mode: "expired" })
    else if (state.mode === "answered") {
      done = control.update(state)
      if (!done) control.update({ mode: "expired" })
    } else if (state.send) {
      // A local edit can replace a single control without replacing its message.
      control.update({
        ...state,
        send: body => {
          if (
            view.isConnected &&
            !view.closest("[hidden],[inert]") &&
            card.contains(view) &&
            states.get(card) === state
          )
            state.send!(body)
        },
      })
    } else control.update(state)
  }
}

export function setReplyCard(card: Element, state: ReplyState) {
  states.set(card, state)
  refreshReplyCard(card)
}

function options(node: Data) {
  const seen = new Set<string>()
  return items(node.options, 8).flatMap(raw => {
    const option = raw && typeof raw === "object" ? object(raw) : { label: raw }
    const label = flatLabel(text(option.label ?? "", 80))
    if (!label || seen.has(label)) return []
    seen.add(label)
    return [{ label, description: text(option.description ?? "").trim() }]
  })
}

type Edit = { picked: Set<number>; other: string }
const edits = new WeakMap<Element, Edit>()

// Repaint may rebuild a live message with identical text in the same session.
export function restoreReplyEdits(previous: Element, body: Element) {
  const old = previous.querySelectorAll(".dsh-ui-reply")
  body.querySelectorAll(".dsh-ui-reply").forEach((current, index) => {
    const prior = edits.get(old[index]),
      edit = edits.get(current)
    if (edit && prior) {
      edit.picked = new Set(prior.picked)
      edit.other = prior.other
    }
  })
}

export function replyControls(node: Data, titleValue: unknown) {
  const title = flatLabel(text(titleValue ?? "", 80))
  const confirm = node.type === "confirm"
  const choices = confirm
    ? [
        { label: flatLabel(text(node.confirmLabel ?? "", 12)) || tr("确认"), description: "" },
        { label: flatLabel(text(node.cancelLabel ?? "", 12)) || tr("取消"), description: "" },
      ]
    : options(node)
  if (!choices.length) throw invalid
  const multi = !confirm && (node.multi === true || node.multi === "true")
  const hint = typeof node.freetext === "string" ? text(node.freetext).trim() : ""
  const free = !confirm && (!!hint || node.freetext === true)
  const view = el("div", "dsh-ui-options")
  const edit: Edit = { picked: new Set(), other: "" }
  edits.set(view, edit)
  const status = el("small")
  status.setAttribute("role", "status")
  const other = el("input")
  other.placeholder = hint || tr("其他")
  other.setAttribute("aria-label", tr("其他"))
  other.autocomplete = "off"
  const preview = el("div", "dsh-ui-reply-preview")
  const send = button(tr("发送到当前对话"), undefined, "dsh-ui-reply-submit primary")
  let state: ReplyState
  let answer: Set<number> | undefined
  let typed = ""
  if (multi) view.append(el("small", "muted", tr("可多选")))
  const buttons = choices.map(({ label, description }, i) => {
    const choice = button("", undefined, "dsh-ui-choice")
    choice.append(el("span", "", label))
    if (description) choice.append(el("small", "", description))
    choice.onclick = () => {
      if (edit.picked.has(i)) edit.picked.delete(i)
      else {
        if (!multi) edit.picked.clear()
        edit.picked.add(i)
      }
      render()
    }
    view.append(choice)
    return choice
  })
  if (free) view.append(other)
  other.oninput = () => {
    edit.other = other.value
    render()
  }
  view.append(status, preview, send)
  function render() {
    const { mode } = state
    const editing = mode === "live" || mode === "failed" || mode === "busy" || mode === "sending"
    const picked = answer ?? (editing ? edit.picked : new Set<number>())
    buttons.forEach((choice, i) => {
      choice.disabled = !state.send
      choice.setAttribute("aria-pressed", String(picked.has(i)))
    })
    other.disabled = !state.send
    other.hidden = !editing
    if (editing && other.value !== edit.other) other.value = edit.other
    const labels = choices.filter((_, i) => picked.has(i)).map(o => o.label)
    const extra = editing ? flatLabel(edit.other) : ""
    const body =
      labels.length || extra
        ? replyText({
            kind: confirm ? (picked.has(0) ? "confirm" : "cancel") : "choice",
            title,
            value: labels.join("、"),
            other: extra,
          })
        : ""
    const masked = maskSecrets(body)
    preview.textContent = editing ? masked : typed ? tr("其他：{0}", typed) : ""
    preview.hidden = !preview.textContent
    status.textContent =
      masked !== body ? tr("请移除回复中的敏感信息。") : mode === "live" ? "" : tr(captions[mode])
    status.hidden = !status.textContent
    send.hidden = !state.send
    send.disabled = !state.send || !body || masked !== body
    send.onclick = () => state.send?.(body)
  }
  bindReply(view, {
    update(next) {
      state = next
      answer = undefined
      typed = ""
      if (next.mode === "answered") {
        const reply = next.reply!
        answer = new Set()
        if (confirm && (reply.kind === "confirm" || reply.kind === "cancel"))
          answer.add(reply.kind === "confirm" ? 0 : 1)
        if (!confirm && reply.kind === "choice") {
          if (free) typed = reply.other
          choices.forEach(({ label }, i) => {
            if ((multi || !answer!.size) && ("、" + reply.value + "、").includes("、" + label + "、"))
              answer!.add(i)
          })
        }
        if (!answer.size && !typed) return false
      }
      render()
      return next.mode === "answered"
    },
  })
  return view
}

// Native clients also accept a complete standalone answer card without a fence.
// Leave surrounding prose, quoted examples and already fenced code untouched.
export function fenceBareReply(source: string) {
  const block = source.trim()
  if (
    !block.startsWith("{") ||
    !block.endsWith("}") ||
    block.length > 16384 ||
    !/"type"\s*:\s*"(?:options|confirm)"/.test(block)
  )
    return source
  try {
    const value = JSON.parse(block)
    if (["stack", "row", "options", "confirm"].includes(value.type)) return "~~~dsh-ui\n" + block + "\n~~~"
  } catch {
    // An incomplete object is ordinary Markdown.
  }
  return source
}
