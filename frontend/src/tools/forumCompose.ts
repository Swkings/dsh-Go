import { Send } from "lucide"
import { ForumPublish } from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type {
  Category,
  Draft,
  Published,
  User,
} from "../../bindings/github.com/Swkings/dsh-Go/internal/forum/models"
import { tr } from "../i18n"
import { maskSecrets } from "../privacy"
import { button, el, modal } from "../ui"
import { message } from "./forumRender"

// Unsent text stays in memory, separated by account and reply target.
const drafts = new Map<string, Draft>()
type Target = { topicId: number; title: string; replyTo: number } | { categories: Category[]; selected?: number }

export function compose(user: User, target: Target, published: (result: Published, title: string) => void) {
  const replying = "topicId" in target
  const topicId = replying ? target.topicId : 0
  const replyTo = replying ? target.replyTo : 0
  const key = [user.id, topicId, replyTo].join("/")
  const saved = drafts.get(key)
  const dialog = modal(replying ? (replyTo ? tr("回复 #{0}", replyTo) : tr("回复话题")) : tr("新话题"))
  dialog.classList.add("forum-dialog")
  const identity = el("strong", "", maskSecrets("@" + user.username + " · forum.chimneys.ai"))
  const editor = el("div", "tool-list")
  const title = el("input")
  title.value = saved?.title ?? ""
  title.placeholder = tr("标题")
  title.setAttribute("aria-label", title.placeholder)
  title.autocomplete = "off"
  const select = el("select")
  select.setAttribute("aria-label", tr("分类"))
  if (replying) {
    identity.append(" · " + maskSecrets(target.title))
  } else {
    select.add(new Option(tr("选一个分类"), ""))
    for (const c of target.categories) {
      if (c.canCreate) select.add(new Option(maskSecrets(c.name), String(c.id)))
    }
    select.value = String(saved?.categoryId || target.selected || "")
    if (select.selectedIndex < 0) select.selectedIndex = 0
    editor.append(title, select)
  }
  const body = el("textarea")
  body.placeholder = tr("写点什么，支持 Markdown")
  body.setAttribute("aria-label", body.placeholder)
  body.value = saved?.raw ?? ""
  const next = button(tr("核对内容"), undefined, "primary")
  const error = el("p", "problem")
  error.setAttribute("role", "alert")
  editor.append(body, next)
  const preview = el("div", "tool-list")
  preview.hidden = true
  dialog.append(identity, editor, preview, error)

  function save() {
    error.textContent = ""
    const draft: Draft = {
      owner: user.id,
      title: maskSecrets(title.value),
      raw: maskSecrets(body.value),
      categoryId: Number(select.value),
      topicId,
      replyTo,
    }
    if (draft.title || draft.raw || draft.categoryId) drafts.set(key, draft)
    else drafts.delete(key)
    return draft
  }
  title.oninput = body.oninput = select.onchange = save

  next.onclick = () => {
    const saved = save()
    const draft = { ...saved, raw: saved.raw.trim(), title: saved.title.trim() }
    if (!replying && !draft.title) return void (error.textContent = tr("先写标题"))
    if (!replying && !draft.categoryId) return void (error.textContent = tr("选一个分类"))
    if (!draft.raw) return void (error.textContent = tr("写点内容再发"))
    title.value = saved.title
    body.value = saved.raw
    const edit = button(tr("编辑"))
    const submit = button(tr("确认发布"), Send, "primary")
    const controls = el("div", "actions")
    controls.append(edit, submit)
    preview.replaceChildren(el("p", "", tr("请核对以下内容，自动遮挡可能遗漏隐私信息。确认后将发布到论坛。")))
    if (!replying) preview.append(el("strong", "", select.selectedOptions[0].text + " · " + draft.title))
    preview.append(el("pre", "forum-review", draft.raw), controls)
    editor.hidden = true
    preview.hidden = false
    edit.focus()
    edit.onclick = () => {
      preview.hidden = true
      editor.hidden = false
      body.focus()
    }
    submit.onclick = async () => {
      if (!dialog.open || submit.disabled) return
      submit.disabled = edit.disabled = true
      const close = dialog.querySelector("header button") as HTMLButtonElement
      close.disabled = true
      dialog.oncancel = event => event.preventDefault()
      let result: Published
      try {
        // Only the immutable, redacted preview crosses the native boundary.
        result = await ForumPublish(draft, true)
      } catch (e) {
        error.textContent = message(e, true)
        close.disabled = edit.disabled = false
        dialog.oncancel = null
        return
      }
      if (drafts.get(key) === saved) drafts.delete(key)
      if (!dialog.open) return
      dialog.close()
      published(result, draft.title)
    }
  }
  dialog.showModal()
  if (replying) body.focus()
  else title.focus()
  return dialog
}
