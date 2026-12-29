import { ArrowDownToLine, ArrowUpToLine, ChevronLeft, ChevronRight, Copy, Expand } from "lucide"
import { locale, tr } from "./i18n"
import { prepareOutput, outputSlice } from "./toolOutputText"
import { button, el, iconButton, modal } from "./ui"
import "./toolOutput.css"

function breaks(text: string, start = 0, end = text.length) {
  let count = 0
  for (let i = text.indexOf("\n", start); i !== -1 && i < end; i = text.indexOf("\n", i + 1)) count++
  return count
}

function splitPair(text: string, at: number) {
  return /[\uD800-\uDBFF]/.test(text[at - 1]) || (text[at - 1] === "\r" && text[at] === "\n")
}

// Keep the Flutter tool well's 30:70 budget. Diagnostics are usually at the end.
function clip(text: string) {
  const lines = breaks(text) + 1
  if (lines <= 200 && text.length <= 16000) return
  let head = 0
  for (let i = 0; i < 60; i++) {
    const nl = text.indexOf("\n", head)
    if (nl === -1 || nl >= 4800) break
    head = nl + 1
  }
  if (!head) head = splitPair(text, 4800) ? 4799 : 4800
  let tail = text.length
  for (let i = 0; i < 140 && tail; i++) {
    const start = tail < 2 ? 0 : text.lastIndexOf("\n", tail - 2) + 1
    if (text.length - start > 11200) break
    tail = start
  }
  if (tail === text.length) {
    tail -= 11200
    if (splitPair(text, tail)) tail++
  }
  if (head >= tail) return
  const format = new Intl.NumberFormat(locale())
  const hidden = breaks(text, head, tail)
  const gap = hidden
    ? tr("中间省略 {0} 行", format.format(hidden))
    : tr("中间省略 {0} 个字符", format.format(tail - head))
  const summary = tr("共 {0} 行 · {1} 字", format.format(lines), format.format(text.length))
  if (text[head - 1] === "\n") head -= text[head - 2] === "\r" ? 2 : 1
  return { head, tail, gap, summary }
}

// Index once on open. Prefer whole lines, but bound even a multi-MB JSON line.
// Search within a chunk only so single-line output stays linear.
function pageBounds(text: string) {
  const bounds = [0]
  let from = 0
  while (from + 4000 < text.length) {
    const line = text.slice(from, from + 4000).lastIndexOf("\n")
    from += line >= 0 ? line + 1 : 4000
    if (splitPair(text, from)) from--
    bounds.push(from)
  }
  bounds.push(text.length)
  return bounds
}

function viewAll(opener: HTMLElement, output: ReturnType<typeof prepareOutput>, summary: string) {
  const history = opener.closest<HTMLElement>(".history")
  if (!history?.isConnected || history.inert) return
  const dialog = modal(tr("工具输出"))
  dialog.className = "tool-output-page"
  // Own the modal at history level: a turn can finish and hide its tool row
  // while the reader is open.
  history.append(dialog)
  const bounds = pageBounds(output.text)
  const last = bounds.length - 2
  const copy = iconButton(tr("复制全文"), Copy)
  const feedback = el("output")
  copy.onclick = async () => {
    if (!dialog.open) return
    try {
      await navigator.clipboard.writeText(output.text)
      feedback.textContent = tr("已复制")
    } catch {
      feedback.textContent = tr("无法访问剪贴板，请选中文本手动复制")
    }
  }
  dialog.querySelector("header")!.insertBefore(copy, dialog.querySelector("header button"))
  const body = el("pre")
  body.tabIndex = 0
  body.setAttribute("aria-label", tr("工具输出"))
  const bar = el("footer")
  const start = iconButton(tr("回到开头"), ArrowUpToLine)
  const prev = iconButton(tr("上一页"), ChevronLeft)
  const next = iconButton(tr("下一页"), ChevronRight)
  const end = iconButton(tr("跳到末尾"), ArrowDownToLine)
  const count = el("output")
  const seek = el("input")
  seek.type = "range"
  seek.min = "1"
  seek.max = String(last + 1)
  seek.setAttribute("aria-label", tr("页码"))
  seek.oninput = () => show(seek.valueAsNumber - 1)
  let page = 0
  function show(index: number, bottom = false) {
    page = index
    body.replaceChildren(outputSlice(output, bounds[index], bounds[index + 1]))
    body.scrollTop = bottom ? body.scrollHeight : 0
    prev.disabled = index === 0
    next.disabled = index === last
    count.textContent = tr("第 {0} / {1} 页", index + 1, last + 1)
    seek.value = String(index + 1)
    seek.setAttribute("aria-valuetext", count.textContent)
  }
  start.onclick = () => show(0)
  prev.onclick = () => show(page - 1)
  next.onclick = () => show(page + 1)
  end.onclick = () => show(last, true)
  const position = el("div")
  position.append(count)
  if (last) position.append(seek)
  bar.append(start)
  if (last) bar.append(prev)
  bar.append(position)
  if (last) bar.append(next)
  bar.append(end)
  dialog.append(el("small", "", summary), feedback, body, bar)
  dialog.onkeydown = event => {
    if (event.key === "Escape") {
      event.preventDefault()
      dialog.close()
    }
  }
  dialog.addEventListener("close", () => {
    if (opener.isConnected && !opener.closest("[hidden],[inert],.tool-hidden,.turn-hidden"))
      opener.focus({ preventScroll: true })
  })
  show(0)
  dialog.showModal()
  body.focus()
}

export function toolOutput(raw: string) {
  const output = prepareOutput(raw)
  const { text } = output
  const preview = clip(text)
  const pre = el("pre")
  if (!preview) {
    pre.append(outputSlice(output, 0, text.length))
    return pre
  }
  const gap = button(preview.gap, undefined, "tool-output-gap")
  const open = button(tr("查看全部"), Expand)
  for (const trigger of [gap, open]) {
    trigger.setAttribute("aria-haspopup", "dialog")
    trigger.onclick = () => viewAll(trigger, output, preview.summary)
  }
  pre.tabIndex = 0
  pre.append(
    outputSlice(output, 0, preview.head),
    "\n",
    gap,
    "\n",
    outputSlice(output, preview.tail, text.length),
  )
  const bar = el("div", "tool-output-more")
  bar.append(el("small", "", preview.summary), open)
  const wrap = el("div")
  wrap.append(pre, bar)
  return wrap
}
