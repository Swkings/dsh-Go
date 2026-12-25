import { lexer, walkTokens } from "marked"
import { tr } from "./i18n"
import { maskSecrets } from "./privacy"
import { el, markdown } from "./ui"
import "./dshUI.css"

// Follow DshUiLimits and DshUiProfile in the original client. An unsupported
// or oversized component leaves the whole fence readable, without losing rows.
const invalid = Symbol()
type Data = Record<string, unknown>

function object(value: unknown): Data {
  if (!value || typeof value !== "object" || Array.isArray(value)) throw invalid
  return value as Data
}

function items(value: unknown, max: number) {
  const rows: unknown = Array.isArray(value) ? value : object(value).item
  if (!Array.isArray(rows) || !rows.length || rows.length > max) throw invalid
  return rows as unknown[]
}

const numbers = new Intl.NumberFormat("en", { maximumFractionDigits: 2 })
function text(value: unknown, max = 200) {
  if (typeof value === "number" && Number.isFinite(value))
    return Math.abs(value) >= 10000 ? numbers.format(value) : String(Number(value.toFixed(2)))
  if (typeof value === "boolean") return String(value)
  if (typeof value !== "string" || value.length > max) throw invalid
  // A JSON escape can decode to a credential after the transcript was masked.
  return maskSecrets(value)
}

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
    return columns.map((_, i) => (row[i] == null ? "" : text(row[i], 80)))
  })
  const head = table.createTHead().insertRow()
  const body = table.createTBody()
  const aligns = columns.map(({ label, align }, i) => {
    const end =
      align === "end" ||
      align === "right" ||
      (align == null && rows.every(row => !row[i] || /^[-+−]?[\d,]+(\.\d+)?%?$/.test(row[i])))
    const th = el("th", end ? "numeric" : "", text(label, 40))
    th.scope = "col"
    head.append(th)
    return th.className
  })
  for (const row of rows) {
    const line = body.insertRow()
    row.forEach((value, i) => line.append(el("td", aligns[i], value)))
  }
  return table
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

function cardFor(source: string) {
  if (source.length > 16384 || new TextEncoder().encode(source).length > 16384) throw invalid
  const json: unknown = JSON.parse(source)
  const root = Array.isArray(json) ? { type: "stack", children: json } : object(json)
  let nodes = 0
  function render(node: Data, depth: number): HTMLElement {
    if (
      depth > 6 ||
      ++nodes > 40 ||
      node.data != null ||
      node.calc != null ||
      node.bind != null ||
      node.action != null
    )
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
      case "steps":
        return steps(node)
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
  return card
}

// Marked also emits a code block at EOF for an interrupted fence. Inspect
// the original tokens only for possible cards, leaving ordinary Markdown alone.
export function assistantMarkdown(masked: string) {
  const body = markdown(masked)
  if (!masked.includes("dsh-ui")) return body
  const blocks = body.querySelectorAll("pre > code")
  let index = 0
  walkTokens(lexer(masked), token => {
    if (token.type !== "code") return
    const block = blocks[index++]?.parentElement
    if (!block || token.lang !== "dsh-ui") return
    const raw = token.raw.trimEnd()
    const fence = raw.match(/^ {0,3}(\x60{3,}|~{3,})/)?.[1]
    const last = raw.slice(raw.lastIndexOf("\n") + 1).trim()
    if (!fence || !last.startsWith(fence)) return
    try {
      const card = cardFor(token.text)
      const original = el("details", "dsh-ui-source")
      original.append(el("summary", "", tr("查看原文")))
      block.replaceWith(card)
      original.append(block)
      card.append(original)
    } catch (error) {
      if (error !== invalid && !(error instanceof SyntaxError)) throw error
    }
  })
  return body
}
