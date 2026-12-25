import { ArrowLeft, Copy, MapPin } from "lucide"
import * as service from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type { Chat, SearchHit } from "../../bindings/github.com/Swkings/dsh-Go/internal/tavern/models"
import { tr } from "../i18n"
import { maskSecrets } from "../privacy"
import { button, el } from "../ui"
import { field, row } from "./common"

const fold = (s: string) => s.replace(/[A-Z]+/g, word => word.toLowerCase())
const flatten = (s: string) => s.replace(/\s+/g, " ")

// Match the original whitespace before flattening the preview. Only ASCII
// letters fold in the library, so the offsets still point into the original.
function highlight(target: HTMLElement, text: string, query: string, snippet = false) {
  const at = fold(text).indexOf(fold(query))
  if (at < 0) {
    target.textContent = snippet ? flatten(text).trim() : text
    return
  }
  let before = text.slice(0, at)
  let match = text.slice(at, at + query.length)
  let after = text.slice(at + query.length)
  if (snippet) {
    const lead = Array.from(flatten(before).trimStart())
    before = (lead.length > 20 ? "…" : "") + lead.slice(-20).join("")
    match = flatten(match)
    after = flatten(after).trimEnd()
  }
  target.append(before, el("mark", "", match), after)
}

export function searchTavern(
  dialog: HTMLDialogElement,
  cardID: string,
  id: string,
  current: () => boolean,
  commit: (chat: Chat, node: number, scroll: boolean) => void,
) {
  dialog.classList.add("tavern-search")
  const input = field(tr("一句话、一个词"), "search")
  const status = el("small", "", tr("搜索本局全部分支的可见消息，最多显示最新的 50 条。点结果看全文。"))
  status.setAttribute("role", "status")
  const results = el("div", "tavern-search-results")
  const pane = el("div", "tavern-search-detail")
  pane.hidden = true
  dialog.append(input, status, results, pane)

  let timer: number | undefined
  let pending: ReturnType<typeof service.TavernSearch> | undefined
  let ticket = 0
  const active = (asked: number) => ticket === asked && dialog.open && current()
  function invalidate() {
    ticket++
    clearTimeout(timer)
    void pending?.cancel?.()
    pending = undefined
  }

  function open(hit: SearchHit, query: string, trigger: HTMLButtonElement, asked: number) {
    if (!active(asked) || !pane.hidden) return
    input.hidden = status.hidden = results.hidden = true
    pane.hidden = false
    const who = el("strong")
    const whole = el("div", "tavern-search-whole")
    whole.tabIndex = 0
    highlight(who, hit.speaker, query)
    highlight(whole, hit.text, query)
    const back = button(tr("返回列表"), ArrowLeft)
    const copy = button(tr("复制"), Copy, "tavern-search-copy")
    const go = button(tr("前往这条消息"), MapPin, "primary tavern-search-go")
    const note = el("small", "", tr("前往会切换到该消息所在的分支。"))
    note.setAttribute("role", "status")
    const visible = () => active(asked) && pane.contains(whole)
    function returnToList() {
      if (!visible() || back.disabled) return
      pane.replaceChildren()
      pane.hidden = true
      input.hidden = status.hidden = results.hidden = false
      trigger.focus()
    }
    back.onclick = returnToList
    copy.onclick = async () => {
      if (!visible()) return
      copy.disabled = true
      try {
        await navigator.clipboard.writeText(hit.text)
        if (!visible()) return
        returnToList()
        status.textContent = tr("已复制")
      } catch {
        if (!visible()) return
        window.getSelection()?.selectAllChildren(whole)
        note.textContent = tr("无法访问剪贴板，请选中文本手动复制")
      } finally {
        copy.disabled = false
      }
    }
    go.onclick = async () => {
      if (!visible()) return
      go.disabled = back.disabled = copy.disabled = true
      note.textContent = tr("正在处理…")
      try {
        const next = await service.TavernChange(cardID, id, hit.node, "select", "")
        const index = next.branches?.findIndex(branch => branch.node === hit.node) ?? -1
        if (next.id === id && index >= 0 && next.messages?.[index]) {
          // Closing the search dismisses the jump, not an already committed selection.
          const scroll = visible()
          if (dialog.open) dialog.close()
          commit(next, hit.node, scroll)
          return
        }
      } catch {
        if (!visible()) return
      }
      back.disabled = copy.disabled = false
      note.textContent = tr("无法定位这条消息，请重新搜索。")
    }
    pane.replaceChildren(row(back, copy), who, whole, note, go)
    whole.focus()
  }

  async function search(query: string, asked: number) {
    if (!active(asked)) return
    try {
      pending = service.TavernSearch(cardID, id, query)
      const hits = await pending
      if (!active(asked)) return
      status.textContent = hits?.length
        ? tr("找到 {0} 条，新的在前", hits.length)
        : tr("没有找到「{0}」", maskSecrets(query))
      for (const item of hits ?? []) {
        const hit = { node: item.node, speaker: maskSecrets(item.speaker), text: maskSecrets(item.text) }
        const trigger = button("", undefined, "tavern-search-hit")
        trigger.dataset.node = String(hit.node)
        const who = el("strong")
        const excerpt = el("span")
        highlight(who, hit.speaker, query)
        highlight(excerpt, hit.text, query, true)
        trigger.append(who, excerpt)
        trigger.onclick = () => open(hit, query, trigger, asked)
        results.append(trigger)
      }
    } catch {
      if (active(asked)) status.textContent = tr("搜索失败，请重试。")
    } finally {
      if (ticket === asked) pending = undefined
    }
  }

  const idle = status.textContent
  function changed(composing = false) {
    invalidate()
    results.replaceChildren()
    const query = input.value.trim()
    status.textContent = !query || composing ? idle : tr("正在搜索消息…")
    const asked = ticket
    if (query && !composing) timer = window.setTimeout(() => search(query, asked), 250)
  }
  input.oninput = event => changed((event as InputEvent).isComposing)
  input.addEventListener("compositionstart", () => changed(true))
  input.addEventListener("compositionend", () => changed())
  dialog.addEventListener("close", invalidate, { once: true })
  dialog.showModal()
  input.focus()
}
