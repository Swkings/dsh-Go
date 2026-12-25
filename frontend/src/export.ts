import { tr } from "./i18n"
import { FileDown, LockKeyhole } from "lucide"
import { api, type Message } from "./api"
import { button, el, errorText, icon, modal, notify } from "./ui"
import { confirmHosted } from "./hosted"
import { conversationText, redact } from "./exportContent"
import { replayError, replayReview } from "./replayReview"
import "./replay.css"
export { conversationText, redact }

export function reviewExport(title: string, messages: Message[], hasMore: boolean) {
  const dialog = modal(tr("导出对话"))
  dialog.className = "export-dialog"
  const explanation = el("p", "", tr("只保存已加载的文字。自动遮挡可能遗漏敏感内容，请核对并删去不宜保留的信息。"))
  if (hasMore) explanation.prepend(tr("还有更早的消息未加载。"))
  const options = el("div", "export-options")
  function toggle(text: string, parent: HTMLElement) {
    const label = el("label")
    const input = el("input")
    input.type = "checkbox"
    label.append(input, text)
    parent.append(label)
    return input
  }
  const format = el("select")
  format.setAttribute("aria-label", tr("导出格式"))
  format.add(new Option(tr("纯文本") + " (.txt)", "text"))
  format.add(new Option(tr("对话回放文件") + " (.dshgo)", "replay"))
  if (import.meta.env.MODE !== "ohos") format.add(new Option(tr("在线加密分享"), "hosted"))
  options.append(format)
  const thinking = toggle(tr("包含思考过程"), options)
  const tools = toggle(tr("包含工具调用和输出"), options)
  const preview = el("textarea")
  preview.spellcheck = false
  preview.setAttribute("aria-label", tr("核对并编辑导出内容"))
  const editor = el("div")
  let replay: ReturnType<typeof replayReview> | undefined
  const controls = el("div", "actions")
  const checked = toggle(tr("我已核对以上内容"), controls)
  const save = button(tr("选择保存位置"), FileDown, "primary")
  const problem = el("p", "problem")
  problem.setAttribute("role", "alert")
  function review() {
    checked.checked = false
    save.disabled = true
  }
  function update() {
    const online = format.value === "hosted"
    problem.textContent = ""
    save.replaceChildren(icon(online ? LockKeyhole : FileDown), online ? tr("确认分享设置") : tr("选择保存位置"))
    replay = format.value === "text" ? undefined : replayReview(title, messages, thinking.checked, tools.checked)
    if (!replay) preview.value = conversationText(title, messages, thinking.checked, tools.checked)
    editor.replaceChildren(replay?.root ?? preview)
    review()
  }
  format.onchange = thinking.onchange = tools.onchange = update
  preview.oninput = editor.oninput = () => {
    // Don't replace hand edits with a new rendering of the transcript.
    format.disabled = thinking.disabled = tools.disabled = true
    review()
  }
  checked.onchange = () => {
    save.disabled = !checked.checked || !(replay ? replay.valid() : preview.value.trim())
  }
  save.onclick = async () => {
    const draft = replay?.review()
    const reviewed = redact(preview.value)
    if (replay ? !draft : reviewed !== preview.value) {
      if (!replay) preview.value = reviewed
      problem.textContent = tr("已遮挡更多敏感内容，请重新核对。")
      review()
      return
    }
    problem.textContent = ""
    if (draft && format.value === "hosted") {
      review()
      confirmHosted(dialog, draft)
      return
    }
    save.disabled = true
    try {
      if (await (draft ? api.saveReplay(draft) : api.saveConversation(reviewed))) {
        dialog.close()
        notify(tr("已保存对话"))
      }
    } catch (e) {
      const code = errorText(e)
      if (code.includes("share/dialog") || code.includes("export/dialog-failed")) {
        problem.textContent = tr("无法打开文件选择器。")
      } else {
        problem.textContent = replay ? replayError(e) : tr("保存对话失败。")
      }
    } finally {
      save.disabled = !checked.checked
    }
  }
  update()
  controls.append(save)
  dialog.append(explanation, options, editor, problem, controls)
  dialog.showModal()
}
