import { invalid, text, type Data } from "./dshUIFields"
import { maskSecrets } from "./privacy"

function fields(item: unknown) {
  if (item && typeof item === "object" && !Array.isArray(item)) return item as Data
}

function scalar(value: unknown) {
  if (typeof value === "string") return value
  if (typeof value === "boolean" || (typeof value === "number" && Number.isFinite(value))) return text(value)
  return ""
}

function clip(value: string, max = 200) {
  const masked = maskSecrets(value)
  return masked.length > max ? masked.slice(0, max).replace(/[\uD800-\uDBFF]$/, "") + "…" : masked
}

export function question(raw: Data) {
  const title = scalar(raw.question ?? raw.text ?? raw.title).trim()
  if (!title || !Array.isArray(raw.options)) throw invalid
  const labels: string[] = []
  const indices = new Map<number, number>()
  const dropped = new Set<unknown>()
  // The eight-option limit and numeric answers both refer to source positions.
  for (const [i, item] of raw.options.entries()) {
    const label = scalar(fields(item)?.label ?? item).trim()
    if (!label) continue
    if (i >= 8) {
      dropped.add(i)
      dropped.add(label)
    } else {
      indices.set(i, labels.length)
      labels.push(label)
    }
  }
  if (labels.length < 2) throw invalid
  const answers = new Set<number>()
  const answer = raw.answer ?? raw.answers ?? raw.correct
  for (const value of Array.isArray(answer) ? answer : [answer]) {
    const key = typeof value === "string" ? value.trim() : value
    const index = typeof key === "number" ? indices.get(key) : typeof key === "string" ? labels.indexOf(key) : -1
    if (index != null && index >= 0) answers.add(index)
    else if (dropped.has(key)) throw invalid
  }
  if (!answers.size) throw invalid
  return {
    title: clip(title, 2000),
    labels: labels.map(label => clip(label)),
    answers,
    explain: clip(scalar(raw.explain ?? raw.explanation), 2000),
  }
}

export const checklistLimit = 30

export function tasks(raw: Data) {
  const items = raw.items ?? raw.options
  if (!Array.isArray(items)) throw invalid
  const rows: { label: string; detail: string; done: boolean }[] = []
  for (const item of items) {
    const data = fields(item)
    const label = scalar(data ? (data.label ?? data.text) : item).trim()
    if (!label) continue
    rows.push({
      label: clip(label),
      detail: clip(scalar(data?.detail).trim()),
      done: data?.done === true || data?.checked === true,
    })
    if (rows.length === checklistLimit) break
  }
  if (!rows.length) throw invalid
  return { title: clip(scalar(raw.label ?? raw.title)), rows, truncated: items.length > checklistLimit }
}
