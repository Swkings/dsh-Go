// SPDX-FileCopyrightText: 2026 Fei2411 and the DS Bot contributors
// SPDX-License-Identifier: Apache-2.0
// Adapted from dsh_ui_live.dart. See THIRD_PARTY_NOTICES.md.
import { tr } from "./i18n"
import { button, el } from "./ui"
import { text, type Data } from "./dshUIFields"
import { formMessage } from "./dshUIFormValue"
import { bindReply, type ReplyState } from "./dshUIReply"
import { reviewSections } from "./dshUILayout"
import "./dshUIForm.css"

export function formView(node: Data, body: HTMLElement, inputs: Data[]) {
  let info = {
    inputs,
    label: text(node.label ?? ""),
    submit: text(node.submitLabel ?? "", 80).trim() || tr("预览表单"),
  }
  const view = el("section", "dsh-ui-form")
  const heading = el("strong")
  const area = el("div", "dsh-ui-form-actions")
  const prepare = button(""),
    back = button(tr("取消"))
  const confirm = button(tr("发送到当前对话"), undefined, "primary")
  const status = el("small", "dsh-ui-form-status")
  status.setAttribute("role", "status")
  const preview = el("div", "dsh-ui-form-preview")
  const message = el("div")
  message.tabIndex = -1
  preview.append(el("strong", "", tr("将发送以下消息")), message, back, confirm)
  area.append(prepare, preview, status)
  view.append(heading, body, area)
  let current: ReplyState = { mode: "readonly" }
  let pending = ""
  const fields = () => [...body.querySelectorAll<HTMLFieldSetElement>(".dsh-ui-input")]
  function clear(restore = true) {
    if (restore) reviewSections(body, false)
    pending = ""
    preview.hidden = true
    message.textContent = ""
    for (const problem of body.querySelectorAll(".dsh-ui-form-error")) {
      problem.parentElement?.removeAttribute("aria-invalid")
      problem.remove()
    }
    status.textContent = ""
  }
  function update(state: ReplyState) {
    const { mode, reply } = state
    const answered = mode === "answered" && reply?.kind === "form"
    if (mode !== current.mode || !state.send) clear()
    current = state
    heading.textContent = info.label
    heading.hidden = !info.label
    prepare.textContent = info.submit
    const locked = mode === "sending" || mode === "expired" || mode === "answered"
    fields().forEach((field, i) => (field.disabled = locked || info.inputs[i].readOnly === true))
    const editable = info.inputs.some(input => input.readOnly !== true)
    prepare.hidden = !editable || !state.send || !!pending
    if (answered) status.textContent = tr("已提交")
    else if (mode === "expired" || mode === "answered") status.textContent = tr("已过期")
    else if (mode === "busy") status.textContent = tr("当前暂时无法回复")
    else if (mode === "sending") status.textContent = tr("发送中")
    else if (mode === "failed") status.textContent = tr("未能确认回复，请先核对当前对话。")
    else if (!editable || mode === "readonly") status.textContent = tr("只读")
    return answered
  }
  function checked() {
    const card = view.closest(".dsh-ui-card")
    if (!view.isConnected || !card || view.closest("[hidden],[inert]") || !current.send) return
    const title = card.querySelector(":scope > .dsh-ui-title")?.textContent ?? ""
    const boxes = fields()
    if (boxes.length !== info.inputs.length || boxes.some(box => box.closest("[hidden],[inert]"))) return
    const result = formMessage(title, info.inputs, boxes)
    if (result.errors) {
      for (const [field, reason] of result.errors) {
        field.setAttribute("aria-invalid", "true")
        field.append(el("small", "dsh-ui-form-error", reason))
      }
      body.querySelector<HTMLElement>("[aria-invalid=true] :is(input,textarea,select,button):enabled")?.focus()
    } else if (result.error) status.textContent = result.error
    return result.message
  }
  prepare.onclick = () => {
    if (prepare.hidden || view.closest("[hidden],[inert]")) return
    clear()
    reviewSections(body, true)
    const candidate = checked()
    if (!candidate) return reviewSections(body, false)
    pending = candidate
    message.textContent = pending
    prepare.hidden = true
    preview.hidden = false
    message.focus()
  }
  back.onclick = () => {
    clear()
    update(current)
    prepare.focus()
  }
  confirm.onclick = () => {
    if (!pending || !current.send) return
    const candidate = pending
    clear(false)
    update(current)
    const same = checked() === candidate
    reviewSections(body, false)
    if (same) current.send(candidate)
  }
  bindReply(view, { update })
  return {
    view,
    info,
    changed(next = info) {
      info = next
      clear()
      update(current)
    },
  }
}
