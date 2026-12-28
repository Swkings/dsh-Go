import * as service from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type { PackAuthorDraft } from "../../bindings/github.com/Swkings/dsh-Go/internal/tavern/models"
import { locale, tr } from "../i18n"
import { maskSecrets } from "../privacy"
import { button, el } from "../ui"
import { row } from "./common"
import { tavernError } from "./tavernError"

export function bookDrafts(dialog: HTMLDialogElement, refreshed?: (id: string) => Promise<void>) {
  const panel = el("details", "tavern-book-drafts")
  const body = el("fieldset", "tool-list")
  const status = el("p", "muted")
  const problem = el("p", "problem")
  status.setAttribute("role", "status")
  problem.setAttribute("role", "alert")
  panel.append(el("summary", "", tr("世界书草稿")), body, status, problem)
  panel.ontoggle = () => {
    if (!panel.open) return
    panel.ontoggle = null
    void load()
  }

  function show(drafts: PackAuthorDraft[]) {
    const source = el("select")
    source.setAttribute("aria-label", tr("世界书草稿"))
    const books = el("select")
    books.setAttribute("aria-label", tr("独立世界书"))
    const save = button(tr("另存为新书"), undefined, "primary")
    const confirm = button(tr("确认另存"), undefined, "primary")
    const cancel = button(tr("取消"))
    const actions = row(confirm, cancel)
    for (const [index, item] of drafts.entries()) {
      const text = tr(
        "旧稿 {0} · 修订 {1} · {2} 项变更 · {3} 本世界书",
        index + 1,
        item.revision,
        item.changes,
        item.books?.length ?? 0,
      )
      const date = new Date(item.updatedAt)
      source.append(
        el("option", "", Number.isNaN(date.valueOf()) ? text : text + " · " + date.toLocaleString(locale())),
      )
    }
    function review(active: boolean) {
      source.disabled = books.disabled = save.hidden = active
      actions.hidden = !active
      status.textContent = problem.textContent = ""
    }
    function select() {
      review(false)
      books.replaceChildren()
      for (const [index, book] of (drafts[source.selectedIndex].books ?? []).entries()) {
        const title = maskSecrets(book.name).trim()
        const count = tr("世界书 {0} · {1} 条", index + 1, book.entries)
        books.append(el("option", "", title ? count + " · " + title : count))
      }
      save.disabled = !books.length
    }
    source.onchange = select
    books.onchange = () => review(false)
    save.onclick = () => {
      review(true)
      cancel.focus()
    }
    cancel.onclick = () => {
      review(false)
      save.focus()
    }
    confirm.onclick = async () => {
      if (!dialog.open || body.disabled || actions.hidden) return
      const draft = drafts[source.selectedIndex]
      const book = draft.books?.[books.selectedIndex]
      if (!book) return
      body.disabled = true
      try {
        const result = await service.TavernSaveAuthorBook(draft.id, draft.revision, book.id)
        if (!dialog.open) return
        review(false)
        status.textContent = tr("已另存为未启用的新书，共 {0} 条。", result.entries)
        await refreshed?.(result.id)
      } catch (e) {
        if (!dialog.open) return
        review(false)
        problem.textContent = tavernError(e, "codes-only")
      } finally {
        body.disabled = false
      }
    }
    select()
    body.append(
      source,
      books,
      el("p", "muted", tr("每次另存一本独立世界书。原书和草稿保持不变，新书需要在对话中手动启用。")),
      save,
      actions,
    )
  }

  async function load() {
    body.replaceChildren()
    status.textContent = tr("正在加载…")
    problem.textContent = ""
    try {
      const drafts = await service.TavernBookAuthorDrafts()
      if (!dialog.open) return
      status.textContent = ""
      if (drafts?.length) show(drafts)
      else status.textContent = tr("没有可另存的世界书草稿。")
    } catch (e) {
      if (!dialog.open) return
      status.textContent = ""
      problem.textContent = tavernError(e, "codes-only")
      const retry = button(tr("重试"))
      retry.onclick = load
      body.append(retry)
    }
  }
  return panel
}
