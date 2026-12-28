import * as service from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type {
  BookInfo,
  Card,
  PackAuthorDraft,
} from "../../bindings/github.com/Swkings/dsh-Go/internal/tavern/models"
import { tr } from "../i18n"
import { maskSecrets } from "../privacy"
import { button, el } from "../ui"
import { row } from "./common"
import { tavernError } from "./tavernError"
import type { CastShelf } from "./tavernPackCast"

export function authorCopies(
  dialog: HTMLDialogElement,
  fields: HTMLFieldSetElement,
  card: Card,
  update: CastShelf,
  savedBook: (book: BookInfo) => void,
) {
  const cardActions = el("div", "tool-row")
  const result = el("p", "tavern-author-result")
  result.setAttribute("role", "status")
  const review = el("fieldset", "tavern-library tavern-pack-resource tavern-author-review")

  function restore() {
    review.remove()
    review.replaceChildren()
    fields.disabled = fields.hidden = false
  }

  function action(draft: PackAuthorDraft, revision: string, book?: { id: string; label: string }) {
    const title = book ? tr("另存为新书") : tr("另存为新角色")
    const save = button(title, undefined, book ? "tavern-author-save-book" : "tavern-author-save-card")
    if (book) save.setAttribute("aria-label", title + " · " + book.label)
    save.onclick = () => {
      if (!dialog.open || fields.disabled || !fields.contains(save)) return
      const cancel = button(tr("取消"), undefined, "tavern-author-cancel")
      const confirm = button(tr("确认另存"), undefined, "primary tavern-author-confirm")
      const problem = el("p", "problem")
      problem.setAttribute("role", "alert")
      const notice = book
        ? tr("只另存这本世界书。原书和草稿保持不变，不复制外部媒体或授权。新书需要在对话中手动启用。")
        : tr("只另存这份修订中的角色卡 JSON，包含内联内容。不会复制外部媒体、聊天或授权。原卡和草稿保持不变。")
      result.textContent = ""
      fields.hidden = fields.disabled = true
      review.append(
        el("strong", "", title + " · " + (book?.label ?? maskSecrets(card.name))),
        el("small", "", revision),
        el("p", "", notice),
        problem,
        row(cancel, confirm),
      )
      dialog.append(review)
      cancel.focus()

      function current() {
        return dialog.open && review.contains(confirm) && fields.contains(save)
      }
      function back() {
        restore()
        save.focus()
      }
      cancel.onclick = () => {
        if (current() && !review.disabled) back()
      }
      let created = ""
      confirm.onclick = async () => {
        if (!current() || review.disabled || confirm.hidden) return
        review.disabled = true
        problem.textContent = ""
        try {
          if (book) {
            const copy = await service.TavernSaveCardAuthorBook(card.id, draft.id, draft.revision, book.id)
            if (!current()) return
            if (!copy?.id || copy.active || copy.embedded) throw new Error()
            savedBook(copy)
            back()
            result.textContent = tr("已另存为未启用的新书，共 {0} 条。", copy.entries)
            return
          }
          // Save As allocates a new ID on every call. Retry only the shelf read after a successful write.
          if (!created) created = await service.TavernSaveAuthorCard(card.id, draft.id, draft.revision)
          if (!current()) return
          if (!created) throw new Error()
          const shelf = await service.TavernShelf().catch(() => null)
          if (!current()) return
          const found = shelf?.find(item => item.card.id === created)
          if (!found || !shelf) {
            problem.textContent = tr("暂时无法在角色架核对新角色，请刷新角色架。")
            confirm.textContent = tr("刷新角色架")
            return
          }
          update(shelf, created)
          back()
          result.textContent = tr("已创建独立角色「{0}」。", maskSecrets(found.card.name))
        } catch (error) {
          if (!current()) return
          const code = error instanceof Error ? error.message : String(error)
          const uncertain = tr("无法确认另存结果。请先检查角色架或世界书列表，避免重复创建。")
          problem.textContent =
            code === "tavern/pack-draft-stale"
              ? tr("草稿已更改，请重新打开并核对修订。")
              : code === "tavern/pack-storage"
                ? tavernError(error, "codes-only") + " " + uncertain
                : uncertain
          confirm.hidden = true
          cancel.textContent = tr("返回")
        } finally {
          review.disabled = false
        }
      }
    }
    return save
  }

  function select(draft: PackAuthorDraft | undefined, revision: string) {
    restore()
    result.textContent = ""
    cardActions.replaceChildren()
    cardActions.hidden = !draft?.canSaveCard
    if (draft?.canSaveCard) cardActions.append(action(draft, revision))
    const allowed = new Set(draft?.saveBookIds)
    return (choice: HTMLLabelElement, id: string, label: string) =>
      draft && allowed.has(id) ? row(choice, action(draft, revision, { id, label })) : choice
  }

  return { cardActions, result, select }
}
