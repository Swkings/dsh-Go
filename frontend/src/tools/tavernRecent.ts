import { TavernRecent } from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type { Recent } from "../../bindings/github.com/Swkings/dsh-Go/internal/tavern/models"
import { locale, tr } from "../i18n"
import { maskSecrets } from "../privacy"
import { button, el } from "../ui"
import { field, row } from "./common"
import { tavernError } from "./tavernError"

export function showRecent(
  dialog: HTMLDialogElement,
  draft: boolean,
  selected: (item: Recent) => boolean,
  open: (item: Recent) => Promise<void>,
) {
  dialog.classList.add("tavern-search", "tavern-recent")
  const input = field(tr("搜索角色、标题或末条消息"), "search")
  const search = button(tr("搜索"))
  const status = el("div", "muted")
  status.setAttribute("role", "status")
  const list = el("div", "tavern-search-results")
  const form = el("form")
  search.type = "submit"
  form.append(row(input, search))
  dialog.append(form, status, list)
  let pending: ReturnType<typeof TavernRecent> | undefined

  async function choose(item: Recent) {
    if (selected(item)) return dialog.close()
    if (list.inert) return
    list.inert = form.inert = true
    try {
      await open(item)
    } catch (error) {
      status.textContent = tavernError(error)
    } finally {
      list.inert = form.inert = false
    }
  }

  function result(item: Recent) {
    const hit = button("", undefined, "tavern-search-hit")
    const name = item.title && item.title !== item.name ? item.name + " · " + item.title : item.name
    hit.append(
      el("strong", "", maskSecrets(name)),
      el("span", "", maskSecrets(item.preview)),
      el("small", "muted", new Date(item.updatedAt).toLocaleString(locale())),
    )
    if (selected(item)) hit.setAttribute("aria-current", "true")
    hit.onclick = () => {
      if (!draft || selected(item)) return void choose(item)
      const discard = button(tr("丢弃"), undefined, "danger")
      discard.onclick = () => void choose(item)
      status.replaceChildren(tr("未发送的草稿会被清除。"), row(el("strong", "", maskSecrets(name)), discard))
      discard.focus()
    }
    return hit
  }

  async function load() {
    void pending?.cancel()
    const query = input.value.trim()
    status.textContent = tr("正在加载…")
    list.replaceChildren()
    const request = TavernRecent(query)
    pending = request
    try {
      const matches = await request
      if (!dialog.open || pending !== request) return
      status.textContent = matches?.length ? "" : tr("没有匹配的对话")
      for (const item of matches ?? []) list.append(result(item))
    } catch (error) {
      if (dialog.open && pending === request) status.textContent = tavernError(error)
    } finally {
      if (pending === request) pending = undefined
    }
  }
  form.onsubmit = event => {
    event.preventDefault()
    void load()
  }
  input.oninput = () => {
    if (!input.value) void load()
  }
  dialog.addEventListener("close", () => void pending?.cancel(), { once: true })
  dialog.showModal()
  input.focus()
  void load()
}
