import * as service from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type { DeepSeekSession } from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/models"
import type {
  Character,
  Chat,
  DeepSeekImported,
} from "../../bindings/github.com/Swkings/dsh-Go/internal/tavern/models"
import { locale, tr } from "../i18n"
import { maskSecrets } from "../privacy"
import { button, el, errorText, notify } from "../ui"
import { field, row } from "./common"
import "./tavernDeepSeek.css"

function failure(error: unknown) {
  const code = errorText(error)
  if (code.includes("tavern/deepseek-export")) return tr("这不是 DeepSeek 导出的 ZIP，或者文件损坏了")
  if (code.includes("tavern/migration-changed")) return tr("预览后数据发生了变化，请重新选择并核对。")
  if (code.includes("share/dialog")) return tr("无法打开文件选择器。")
  if (code.includes("share/read")) return tr("无法读取所选文件，请检查文件是否仍可访问。")
  if (code.includes("tavern/storage")) return tr("无法读写本机资源库，请检查可用空间和权限。")
  return tr("无法确认导入结果，请重新选择 ZIP 核对。")
}

async function discard(id: string) {
  try {
    await service.TavernDiscardDeepSeek(id)
  } catch {
    notify(tr("未能释放导入预览，请重新选择文件。"))
  }
}

const title = (s: DeepSeekSession) => maskSecrets(s.title).trim() || tr("未命名对话")

export function importTavernDeepSeek(
  dialog: HTMLDialogElement,
  show: (shelf: Character[], cardID: string, chat: Chat) => void,
) {
  dialog.classList.add("tavern-deepseek")
  const source = button(tr("选择 DeepSeek ZIP"), undefined, "tavern-deepseek-pick")
  const search = field(tr("搜索对话"), "search")
  const state = el("small")
  state.setAttribute("role", "status")
  const problem = el("p", "problem")
  problem.setAttribute("role", "alert")
  const list = el("div", "tavern-deepseek-list")
  const submit = button(tr("确认导入"), undefined, "primary tavern-deepseek-import")
  const form = el("fieldset", "tavern-library")
  form.append(row(source, search), state, list, problem, submit)
  dialog.append(
    el(
      "p",
      "muted",
      tr(
        "选择 DeepSeek 导出的对话 ZIP。文件仅在本机处理，每段对话创建一个独立角色。导入不会调用模型。只有主动发送或请求生成时，历史消息才会提交给配置的模型。",
      ),
    ),
    form,
  )

  let previewID = ""
  let sessions: DeepSeekSession[] = []
  const selected = new Set<string>()
  let imported: DeepSeekImported[] | undefined
  const active = () => dialog.open && !form.disabled
  function release() {
    const id = previewID
    previewID = ""
    if (id) return discard(id)
  }
  dialog.addEventListener("close", () => void release(), { once: true })
  dialog.oncancel = e => {
    if (dialog.inert) e.preventDefault()
  }

  function reset() {
    sessions = []
    selected.clear()
    list.replaceChildren()
    problem.textContent = search.value = ""
    search.hidden = submit.hidden = true
    submit.textContent = tr("确认导入")
  }

  function count() {
    state.textContent = tr("共 {0} 段对话，已选 {1} 段。", sessions.length, selected.size)
    submit.disabled = selected.size === 0
  }

  async function open(target: DeepSeekImported) {
    form.disabled = true
    problem.textContent = ""
    try {
      const shelf = await service.TavernShelf()
      if (!dialog.open) return
      if (!shelf?.some(c => c.card.id === target.cardId && c.chats?.some(s => s.id === target.chatId)))
        throw new Error("tavern/chat-not-found")
      const loaded = await service.TavernChat(target.cardId, target.chatId)
      if (!dialog.open) return
      if (loaded.id !== target.chatId) throw new Error("tavern/chat-not-found")
      show(shelf, target.cardId, loaded)
      if (imported) notify(tr("已导入 {0} 段 DeepSeek 对话。", imported.length))
    } catch {
      if (dialog.open) problem.textContent = tr("暂时无法打开这段对话，请重试或重新选择 ZIP。")
    } finally {
      form.disabled = false
    }
  }

  function entry(session: DeepSeekSession) {
    const summary = el("span")
    const meta = [tr("{0} 条消息", session.messageCount)]
    if (session.updatedAt) meta.push(new Date(session.updatedAt).toLocaleDateString(locale()))
    summary.append(el("strong", "", title(session)), el("small", "", meta.join(" · ")))
    const existing = session.imported
    if (existing) {
      const go = button("", undefined, "tavern-deepseek-existing")
      go.append(summary, el("span", "", tr("已导入 · 打开")))
      go.onclick = () => {
        if (active() && list.contains(go)) void open(existing)
      }
      return go
    }
    const label = el("label")
    const check = el("input")
    check.type = "checkbox"
    check.checked = selected.has(session.id)
    check.onchange = () => {
      if (!active() || !list.contains(check)) return
      if (check.checked) selected.add(session.id)
      else selected.delete(session.id)
      count()
    }
    label.append(check, summary)
    return label
  }

  function filter() {
    const query = search.value.trim().toLowerCase()
    const matches = query ? sessions.filter(s => title(s).toLowerCase().includes(query)) : sessions
    let shown = 0
    list.replaceChildren()
    list.scrollTop = 0
    if (!matches.length) list.append(el("p", "muted", tr("没有匹配的对话")))
    const more = button(tr("加载更多"))
    function page() {
      more.remove()
      for (const session of matches.slice(shown, shown + 30)) list.append(entry(session))
      shown += 30
      if (shown < matches.length) list.append(more)
    }
    more.onclick = page
    page()
  }
  search.oninput = filter

  source.onclick = async () => {
    if (!active()) return
    form.disabled = true
    imported = undefined
    reset()
    state.textContent = tr("正在读取文件…")
    try {
      await release()
      if (!dialog.open) return
      const next = await service.TavernPreviewDeepSeek()
      if (!next) {
        state.textContent = tr("已取消。")
        return
      }
      if (!dialog.open) {
        await discard(next.id)
        return
      }
      sessions = next.sessions ?? []
      if (!sessions.length) {
        state.textContent = tr("此 ZIP 中没有可导入的对话。")
        await discard(next.id)
        return
      }
      previewID = next.id
      search.hidden = false
      submit.hidden = sessions.every(s => !!s.imported)
      count()
      filter()
    } catch (e) {
      state.textContent = ""
      problem.textContent = failure(e)
    } finally {
      form.disabled = false
    }
  }

  submit.onclick = async () => {
    if (!active()) return
    if (imported) return open(imported[0])
    if (!previewID || !selected.size) return
    const ids = sessions.filter(s => selected.has(s.id)).map(s => s.id)
    // Confirmation consumes the preview even on failure. Opening a committed
    // batch can be retried independently without submitting those IDs again.
    dialog.inert = form.disabled = true
    state.textContent = tr("正在处理…")
    problem.textContent = ""
    try {
      const result = await service.TavernImportDeepSeek(previewID, ids)
      if (!dialog.open) return
      reset()
      if (result?.length !== ids.length || result.some((item, i) => item.sessionId !== ids[i])) {
        state.textContent = tr("无法确认导入结果，请重新选择 ZIP 核对。")
        return
      }
      imported = result
      submit.hidden = submit.disabled = false
      submit.textContent = tr("打开对话")
      state.textContent = tr("已导入 {0} 段 DeepSeek 对话。", result.length)
    } catch (e) {
      reset()
      state.textContent = ""
      problem.textContent = failure(e)
      return
    } finally {
      await release()
      dialog.inert = form.disabled = false
    }
    if (dialog.open) await open(imported[0])
  }
  reset()
  dialog.showModal()
  source.focus()
}
