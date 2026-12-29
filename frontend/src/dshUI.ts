import { lexer, walkTokens } from "marked"
import { tr } from "./i18n"
import { fenceBareReply, refreshReplyCard, replyControls } from "./dshUIReply"
import { copyGrid } from "./dshUICsv"
import { expandDetail } from "./dshUIDetail"
import { detailTable } from "./dshUIDetailTable"
import { invalid, items, object, text, type Data } from "./dshUIFields"
import { chart } from "./dshUIChart"
import { dialectCard } from "./dshUIDialect"
import { displayBlock, emptyBlock, tone } from "./dshUIDisplay"
import { richText, styleLayout, styleText } from "./dshUIStyle"
import { plot } from "./dshUIPlot"
import { cardTemplate, resolveCard } from "./dshUILive"
import { bindInputs, editedData, type Draft } from "./dshUIInputData"
import { keepInput, localInput, type Edit } from "./dshUIInputs"
import { formView } from "./dshUIForm"
import { layoutView, type LayoutState } from "./dshUILayout"
import { hasSections, sectionLimit } from "./dshUILayoutData"
import { checklist, quiz, type PickState } from "./dshUIPractice"
import { timer, type ClockState } from "./dshUITimer"
import { disposeTimers } from "./dshUITimerHost"
import { el, markdown } from "./ui"
import "./dshUI.css"

function stepStatus(value: unknown) {
  switch (value) {
    case "done":
    case "completed":
    case "complete":
    case "success":
      return ["good", tr("已完成")]
    case "current":
    case "active":
    case "doing":
    case "in_progress":
    case "running":
      return ["info", tr("进行中")]
    case "failed":
    case "error":
    case "blocked":
      return ["bad", tr("失败")]
    default:
      return ["muted", tr("待开始")]
  }
}

export function steps(raw: Data) {
  const list = el("ol", "dsh-ui-steps")
  for (const item of items(raw.items, 12)) {
    const step = typeof item === "string" ? { label: item } : object(item)
    const [color, status] = stepStatus(step.status)
    const li = el("li")
    const tag = el("span", "", status)
    tag.dataset.tone = color
    const line = el("div", "", text(step.label ?? step.title))
    if (step.detail != null) line.append(el("small", "", text(step.detail)))
    li.append(tag, line)
    list.append(li)
  }
  return list
}

const numericCell = /^\s*[¥$€£+\-−]?\s*\d[\d,]*(\.\d+)?\s*(%|‰|[A-Za-z]{1,3}|[一-鿿]{1,2})?\s*$/

export function table(raw: Data) {
  if (Array.isArray(raw.rows) && !raw.rows.length) return emptyBlock()
  const table = el("table", "dsh-ui-table")
  const columns = items(raw.columns, 8).map(value =>
    typeof value === "string" ? { label: value } : object(value),
  )
  const rows = items(raw.rows, 50).map(row => {
    if (!Array.isArray(row) || row.length > columns.length) throw invalid
    return columns.map((_, i) =>
      typeof row[i] === "number" && Number.isFinite(row[i]) ? String(row[i]) : text(row[i] ?? "", 80),
    )
  })
  const labels = columns.map(col => text(col.label, 40))
  const head = table.createTHead().insertRow()
  const body = table.createTBody()
  const aligns = columns.map(({ align }, i) => {
    const end =
      align === "end" ||
      align === "right" ||
      (align !== "start" &&
        align !== "left" &&
        rows.some(row => row[i]) &&
        rows.every(row => !row[i] || numericCell.test(row[i])))
    const th = el("th", end ? "numeric" : "", labels[i])
    th.scope = "col"
    head.append(th)
    return th.className
  })
  for (const row of rows) {
    const line = body.insertRow()
    row.forEach((value, i) => line.append(el("td", aligns[i], value)))
  }
  const view = el("div")
  const grid = [labels, ...rows]
  if (labels.length > 3 || rows.length > 6) {
    view.append(expandDetail(tr("全屏表格"), () => detailTable(table.cloneNode(true) as HTMLTableElement, grid)))
  }
  view.append(table, copyGrid(grid))
  return view
}

export function compare(raw: Data) {
  const group = el("div", "dsh-ui-row")
  for (const item of items(raw.items, 4)) {
    const choice = object(item)
    const block = el("div", "dsh-ui-compare")
    block.append(el("strong", "", text(choice.title, 40)))
    if (choice.badge != null) block.append(el("small", "", text(choice.badge, 12)))
    const rows = Array.isArray(choice.rows) ? choice.rows : Object.entries(object(choice.rows))
    const list = el("dl")
    for (const pair of items(rows, 8)) {
      const entry: Data = Array.isArray(pair) ? { label: pair[0], value: pair[1] } : object(pair)
      list.append(el("dt", "", text(entry.label ?? entry.name, 40)), el("dd", "", text(entry.value ?? "", 80)))
    }
    block.append(list)
    group.append(block)
  }
  return group
}

type CardProgress = {
  source: string
  picks: Map<number, PickState>
  clocks: Map<number, ClockState>
  layouts: Map<number, LayoutState>
  draft: Draft
}
const progress = new WeakMap<Element, Map<number, CardProgress>>()

function drawCard(
  { root, data, incomplete, limits }: ReturnType<typeof resolveCard>,
  change: Edit,
  saved?: CardProgress,
) {
  const picks = new Map<number, PickState>()
  const clocks = new Map<number, ClockState>()
  const parts: { node: Data; view: HTMLElement }[] = []
  const forms: ReturnType<typeof formView>[] = []
  const layouts = new Map<number, LayoutState>()
  const containers: ReturnType<typeof layoutView>[] = []
  let nodes = 0
  function render(node: Data, depth: number): HTMLElement {
    if (
      depth > limits.depth ||
      ++nodes > limits.nodes ||
      (node.data != null && !(node.type === "chart" && Array.isArray(node.data)))
    )
      throw invalid
    if (node.type === "grid" || node.type === "collapsible" || hasSections(node.type)) {
      const index = nodes
      // Each section header costs a node, even on a hidden page.
      if (hasSections(node.type)) {
        nodes += items(node.items, sectionLimit(node.type)).length
        if (nodes > limits.nodes) throw invalid
      }
      const layout = layoutView(
        node,
        limits.children,
        child => render(child, depth + 1),
        saved?.layouts.get(index),
      )
      layouts.set(index, layout.state)
      containers.push(layout)
      return layout.view
    }
    if (node.type === "row" || node.type === "stack" || node.type === "form") {
      const layout = el("div", node.type === "row" ? "dsh-ui-row" : "dsh-ui-stack")
      const start = parts.length
      for (const child of items(node.children, limits.children)) layout.append(render(object(child), depth + 1))
      if (node.type === "form") {
        const inputs = parts.slice(start).flatMap(part => (typeof part.node.bind === "string" ? [part.node] : []))
        const form = formView(node, layout, inputs)
        forms.push(form)
        return form.view
      }
      return root.v === 2 ? styleLayout(layout, node.style, root.accent) : layout
    }
    const view = typeof node.bind === "string" ? localInput(node, node.bind, change) : display(node)
    parts.push({ node, view })
    return view
  }
  function display(node: Data) {
    switch (node.type) {
      case "text":
      case "callout": {
        const body =
          root.v === 2 && node.type === "text" && Array.isArray(node.spans) && node.spans.length
            ? richText(node.spans, root.accent)
            : markdown(text(node.text, 2000))
        if (node.type === "callout") {
          body.classList.add("dsh-ui-callout")
          body.dataset.tone = tone(node.tone)
        } else if (node.tone === "muted") body.classList.add("muted")
        return root.v === 2 ? styleText(body, node.style, root.accent) : body
      }
      case "timer":
      case "countdown": {
        const prior = saved?.clocks.get(nodes)
        const result = timer(node, prior)
        if ("state" in result) clocks.set(nodes, result.state)
        return result.view
      }
      case "quiz":
      case "checklist": {
        const prior = saved?.picks.get(nodes)
        const { view, state } = node.type === "quiz" ? quiz(node, prior) : checklist(node, prior)
        picks.set(nodes, state)
        return view
      }
      case "options":
      case "confirm":
        return replyControls(node, root.title)
      case "steps":
        return steps(node)
      case "chart":
        return chart(node)
      case "plot":
        return plot(node, data)
      case "table":
        return table(node)
      case "compare":
        return compare(node)
      default:
        return displayBlock(node, root.accent, root.v === 2)
    }
  }
  const card = el("section", "dsh-ui-card")
  const title = root.title != null ? el("strong", "dsh-ui-title", text(root.title, 80)) : null
  if (title) card.append(title)
  card.append(render(root, 1))
  return { card, parts, forms, picks, clocks, title, incomplete, layouts, containers }
}

function cardFor(source: string, saved?: CardProgress) {
  if (source.length > 32768) throw invalid
  const bytes = new TextEncoder().encode(source).length
  if (bytes > 32768) throw invalid
  const json: unknown = JSON.parse(source)
  const dialect = dialectCard(json, { steps, table })
  if (dialect) return { card: dialect, state: undefined, inputs: false }
  if (bytes > 16384) throw invalid
  const template = cardTemplate(Array.isArray(json) ? { type: "stack", children: json } : object(json))
  const inputs = bindInputs(template)
  if (saved?.source !== source) saved = undefined
  const draft = new Map(saved?.draft)
  const frame = drawCard(resolveCard(template, editedData(template.seed, draft), draft), change, saved)
  const { card, title, forms } = frame
  const state: CardProgress = { source, draft, picks: frame.picks, clocks: frame.clocks, layouts: frame.layouts }
  let parts = frame.parts
  const status = el("small", "dsh-ui-incomplete")
  status.setAttribute("role", "status")
  if (inputs)
    card.prepend(
      el(
        "small",
        "dsh-ui-local",
        forms.length
          ? tr("编辑只在本机进行。确认后会将预览内容发到当前对话。请勿填写密码或密钥。")
          : tr("仅在本机计算。请勿输入密码或密钥。"),
      ),
    )
  if (frame.incomplete || inputs) card.append(status)
  if (frame.incomplete) status.textContent = tr("部分数据缺失或无法计算。")
  function change(field: HTMLElement, key: string, value: unknown) {
    if (!card.contains(field)) return false
    const nextDraft = new Map(state.draft).set(key, value)
    let next: ReturnType<typeof drawCard>
    try {
      const data = editedData(template.seed, nextDraft)
      next = drawCard(resolveCard(template, data, nextDraft), change, state)
    } catch (error) {
      if (error !== invalid) throw error
      status.textContent = tr("无法显示计算结果，已保留上一次的值。")
      forms.forEach(form => form.changed())
      return false
    }
    // Bindings never change the layout. Keep the editing element mounted so a
    // drag or text composition continues through every local recalculation.
    next.parts.forEach((part, i) => {
      const old = parts[i]
      if (keepInput(old.node, part.node, old.view === field)) {
        part.view = old.view
        return
      }
      const opened = old.view.querySelectorAll("details")
      part.view
        .querySelectorAll("details")
        .forEach((detail, index) => (detail.open = opened[index]?.open ?? false))
      old.view.replaceWith(part.view)
    })
    if (title && next.title) title.textContent = next.title.textContent
    parts = next.parts
    state.draft = nextDraft
    state.picks = next.picks
    state.clocks = next.clocks
    frame.containers.forEach((layout, i) => layout.update(next.containers[i].info))
    status.textContent = next.incomplete ? tr("部分数据缺失或无法计算。") : ""
    forms.forEach((form, i) => form.changed(next.forms[i].info))
    refreshReplyCard(card)
    return true
  }
  return { card, state, inputs }
}

export function disposeCards(root: Element) {
  disposeTimers(root)
  for (const input of root.querySelectorAll<HTMLFieldSetElement>(".dsh-ui-input")) input.disabled = true
  for (const dialog of root.querySelectorAll<HTMLDialogElement>(".dsh-ui-card dialog[open]")) dialog.close()
}

// Marked also emits a code block at EOF for an interrupted fence. Inspect
// the original tokens only for possible cards, leaving ordinary Markdown alone.
export function assistantMarkdown(masked: string, previous?: Element) {
  masked = fenceBareReply(masked)
  const body = markdown(masked)
  if (!masked.includes("dsh-ui")) return body
  const blocks = body.querySelectorAll("pre > code")
  const oldBody = previous?.querySelector(":scope > .markdown")
  const saved = oldBody && progress.get(oldBody)
  const cards = new Map<number, CardProgress>()
  let cardIndex = 0
  let index = 0
  walkTokens(lexer(masked), token => {
    if (token.type !== "code") return
    const block = blocks[index++]?.parentElement
    if (!block || token.lang !== "dsh-ui") return
    // Broken blocks still occupy a position. Two identical checklists must never exchange ticks.
    const slot = cardIndex++
    const raw = token.raw.trimEnd()
    const fence = raw.match(/^ {0,3}(\x60{3,}|~{3,})/)?.[1]
    const last = raw.slice(raw.lastIndexOf("\n") + 1).trim()
    if (!fence || !last.startsWith(fence)) return
    try {
      const { card, state, inputs } = cardFor(token.text, saved?.get(slot))
      if (state && (inputs || state.picks.size || state.clocks.size || state.layouts.size)) cards.set(slot, state)
      const original = el("details", "dsh-ui-source")
      original.append(el("summary", "", tr("查看原文")))
      block.replaceWith(card)
      original.append(block)
      card.append(original)
    } catch (error) {
      if (error !== invalid && !(error instanceof SyntaxError)) throw error
    }
  })
  if (cards.size) progress.set(body, cards)
  return body
}
