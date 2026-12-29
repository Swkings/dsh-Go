import { lexer, walkTokens } from "marked"
import { tr } from "./i18n"
import { copyGrid } from "./dshUICsv"
import { expandDetail } from "./dshUIDetail"
import { detailTable } from "./dshUIDetailTable"
import { invalid, items, object, text, type Data } from "./dshUIFields"
import { chart } from "./dshUIChart"
import { plot } from "./dshUIPlot"
import { cardTemplate, resolveCard } from "./dshUILive"
import { checklist, quiz, type PickState } from "./dshUIPractice"
import { timer, type ClockState } from "./dshUITimer"
import { disposeTimers } from "./dshUITimerHost"
import { el, markdown } from "./ui"
import "./dshUI.css"

function tone(value: unknown) {
  switch (value) {
    case "good":
    case "success":
    case "positive":
    case "tip":
      return "good"
    case "warn":
    case "warning":
    case "caution":
      return "warn"
    case "bad":
    case "danger":
    case "error":
    case "negative":
      return "bad"
    default:
      return "info"
  }
}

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

function steps(raw: Data) {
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

function table(raw: Data) {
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
      (align == null && rows.every(row => !row[i] || /^[-+−]?[\d,]+(\.\d+)?%?$/.test(row[i])))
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

function compare(raw: Data) {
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

type CardProgress = { source: string; picks: Map<number, PickState>; clocks: Map<number, ClockState> }
const progress = new WeakMap<Element, Map<number, CardProgress>>()

function cardFor(source: string, saved?: CardProgress) {
  if (source.length > 16384 || new TextEncoder().encode(source).length > 16384) throw invalid
  const json: unknown = JSON.parse(source)
  const template = cardTemplate(Array.isArray(json) ? { type: "stack", children: json } : object(json))
  const { root, data, incomplete } = resolveCard(template)
  const picks = new Map<number, PickState>()
  const clocks = new Map<number, ClockState>()
  let nodes = 0
  function render(node: Data, depth: number): HTMLElement {
    if (depth > 6 || ++nodes > 40 || (node.data != null && !(node.type === "chart" && Array.isArray(node.data))))
      throw invalid
    switch (node.type) {
      case "row":
      case "stack": {
        const layout = el("div", "dsh-ui-" + node.type)
        for (const child of items(node.children, 16)) layout.append(render(object(child), depth + 1))
        return layout
      }
      case "text":
      case "callout": {
        const body = markdown(text(node.text, 2000))
        if (node.type === "callout") {
          body.classList.add("dsh-ui-callout")
          body.dataset.tone = tone(node.tone)
        } else if (node.tone === "muted") body.classList.add("muted")
        return body
      }
      case "metric": {
        const value = typeof node.value === "boolean" ? (node.value ? tr("是") : tr("否")) : text(node.value)
        const metric = el("div", "dsh-ui-metric")
        const number = el("strong", "", value)
        if (node.tone) number.dataset.tone = tone(node.tone)
        metric.append(el("small", "", text(node.label)), number)
        if (node.caption != null) metric.append(el("small", "", text(node.caption)))
        return metric
      }
      case "timer":
      case "countdown": {
        const prior = saved?.source === source ? saved.clocks.get(nodes) : undefined
        const result = timer(node, prior)
        if ("state" in result) clocks.set(nodes, result.state)
        return result.view
      }
      case "quiz":
      case "checklist": {
        const prior = saved?.source === source ? saved.picks.get(nodes) : undefined
        const { view, state } = node.type === "quiz" ? quiz(node, prior) : checklist(node, prior)
        picks.set(nodes, state)
        return view
      }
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
        throw invalid
    }
  }
  const card = el("section", "dsh-ui-card")
  if (root.title != null) card.append(el("strong", "dsh-ui-title", text(root.title, 80)))
  card.append(render(root, 1))
  if (incomplete) card.append(el("small", "dsh-ui-incomplete", tr("部分数据缺失或无法计算。")))
  return { card, picks, clocks }
}

export function disposeCards(root: Element) {
  disposeTimers(root)
  for (const dialog of root.querySelectorAll<HTMLDialogElement>(".dsh-ui-card dialog[open]")) dialog.close()
}

// Marked also emits a code block at EOF for an interrupted fence. Inspect
// the original tokens only for possible cards, leaving ordinary Markdown alone.
export function assistantMarkdown(masked: string, previous?: Element) {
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
      const { card, picks, clocks } = cardFor(token.text, saved?.get(slot))
      if (picks.size || clocks.size) cards.set(slot, { source: token.text, picks, clocks })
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
