import type { StateSnapshot } from "../../bindings/github.com/Swkings/dsh-Go/internal/tavern/models"
import { tr } from "../i18n"
import { maskSecrets } from "../privacy"
import { button, el } from "../ui"
import { field } from "./common"
import { StateNumber, stateJSON } from "./tavernStateJSON"

type ObjectValue = Record<string, unknown>

export interface StateField {
  path: string
  title: string
  value: unknown
  sensitive: boolean
}

function object(value: unknown): value is ObjectValue {
  return !!value && typeof value === "object" && !Array.isArray(value) && !(value instanceof StateNumber)
}

function numeric(value: unknown): value is number | StateNumber {
  return typeof value === "number" || value instanceof StateNumber
}

function sensitiveKey(key: string) {
  const probe = key + "=Bearer value"
  return maskSecrets(probe) !== probe
}

// Composite hints discard the keys that identify sensitive fields. Mask each
// whole subtree first, keeping unrelated siblings visible and searchable.
export function maskStateFields(value: unknown): unknown {
  if (Array.isArray(value)) return value.map(maskStateFields)
  if (!object(value)) return value
  return Object.fromEntries(
    Object.entries(value).map(([key, item]) => [key, sensitiveKey(key) ? "••••••" : maskStateFields(item)]),
  )
}

function text(value: unknown): string {
  if (typeof value === "string") return value
  if (Array.isArray(value) && value.length && value.every(v => typeof v === "string")) return value.join("、")
  return stateJSON(value)
}

function line(value: unknown) {
  if (object(value))
    return Object.values(value)
      .filter(item => item !== null)
      .map(text)
      .join(" · ")
  return Array.isArray(value) ? value.map(text).join(" · ") : text(value)
}

function inventory(key: string, item: unknown, list: boolean) {
  let name: unknown = key
  let count: unknown = item
  if (object(item)) {
    if (list) {
      name = ["name", "item", "title", "label", "名称", "名字", "物品"]
        .map(k => item[k])
        .find(v => typeof v === "string" && v)
      if (!name) return line(item)
    }
    count = ["count", "qty", "quantity", "amount", "num", "数量"]
      .map(k => item[k])
      .find(numeric)
  } else if (list) return text(item)
  else if (!numeric(item) && item !== null && item !== true) return key + " · " + text(item)
  return numeric(count) ? name + " ×" + count : String(name)
}

function present(raw: unknown, schema: ObjectValue) {
  const hint = schema["x-dsh-show"]
  const composite = hint === "line" || hint === "tags" || hint === "inventory" || hint === "list"
  const value = composite ? maskStateFields(raw) : raw
  const list = Array.isArray(value)
  const group = list || object(value)
  if (hint === "line") return { lines: [line(value)] }
  if (hint === "tags" && list && value.length) return { lines: value.map(text), style: "tags" }
  if ((hint === "inventory" || hint === "list") && group && Object.keys(value).length) {
    const lines = Object.entries(value).map(([key, item]) => {
      if (hint === "inventory") return inventory(key, item, list)
      return (list ? "" : key + " · ") + (object(item) ? line(item) : text(item))
    })
    return { lines, style: "list" }
  }
  const low = typeof schema.minimum === "number" ? schema.minimum : 0
  const high = schema.maximum
  if (hint === "bar" && numeric(value) && typeof high === "number" && high > low)
    return { lines: [text(value)], bar: Math.min(1, Math.max(0, (Number(value) - low) / (high - low))) }
  if (group && (!list || !value.every(v => typeof v === "string"))) {
    const size = Object.keys(value).length
    if (size) return { lines: [tr("{0} 项", size)], branch: true }
  }
  return { lines: [text(value)] }
}

function childSchema(parent: ObjectValue, key: string) {
  const props = parent.properties
  const child =
    object(props) && Object.hasOwn(props, key)
      ? props[key]
      : object(parent.items) && /^\d+$/.test(key)
        ? parent.items
        : parent.additionalProperties
  return object(child) ? child : {}
}

// Only a single numeric change at this exact path can be shown as a delta.
function changeMarks(changes: StateSnapshot["changes"]) {
  const marks = new Map<string, string>()
  for (const change of changes ?? []) {
    if (typeof change?.path !== "string") continue
    const { path, old, new: next, oldExists, newExists } = change
    let mark = tr("已更改")
    if (
      oldExists === true &&
      newExists === true &&
      typeof old === "number" &&
      typeof next === "number" &&
      Math.max(Math.abs(old), Math.abs(next), Math.abs(next - old)) <= Number.MAX_SAFE_INTEGER &&
      old !== next
    )
      mark = next > old ? "+" + (next - old) : "−" + (old - next)
    for (let at = path; ; at = at.slice(0, at.lastIndexOf("/"))) {
      const seen = marks.has(at)
      marks.set(at, seen || at !== path ? tr("已更改") : mark)
      if (seen || !at) break
    }
  }
  return marks
}

export function stateFields(
  state: StateSnapshot,
  value: unknown,
  expand: Set<string>,
  inspect: (item: StateField) => void,
) {
  const tree = el("div", "tavern-state-tree")
  const search = field(tr("搜索名称或值"), "search")
  const rows = el("div", "tavern-state-rows")
  const marks = changeMarks(state.changes)
  const pins = new Set(state.pinPaths ?? [])
  const schema = !state.legacy && object(state.schema) ? state.schema : {}
  const hidden = new Set(state.hiddenPaths ?? [])
  const rootHidden = hidden.has("")
  // Parent previews must not reveal a nested spoiler. Even search stops at the folded row.
  for (const path of state.hiddenPaths ?? []) {
    for (let at = path.lastIndexOf("/"); at >= 0; at = path.lastIndexOf("/", at - 1)) {
      hidden.add(path.slice(0, at))
      if (!at) break
    }
  }

  function draw() {
    const query = search.value.trim().toLowerCase()
    const fragment = document.createDocumentFragment()
    type Item = StateField & { label: string; depth: number; schema: ObjectValue }
    const pending: Item[] = []
    function children(
      parent: string,
      title: string,
      values: ObjectValue | unknown[],
      depth: number,
      hint: ObjectValue,
    ) {
      const keys = Object.keys(values)
      if (state.legacy && !parent) keys.sort()
      for (const key of keys.reverse()) {
        const label = Array.isArray(values) ? "[" + key + "]" : maskSecrets(key) || '""'
        const path = parent + "/" + key.replaceAll("~", "~0").replaceAll("/", "~1")
        pending.push({
          path,
          label,
          depth,
          sensitive: sensitiveKey(key),
          title: title ? title + " › " + label : label,
          value: (values as ObjectValue)[key],
          schema: childSchema(hint, key),
        })
      }
    }
    if (object(value) && Object.keys(value).length && !rootHidden) children("", "", value, 0, schema)
    else {
      const label = tr("整体值")
      pending.push({ path: "", title: label, label, value, schema, sensitive: false, depth: 0 })
    }
    while (pending.length) {
      const item = pending.pop()!
      const { path, value, title, label, depth } = item
      const folded = hidden.has(path) || item.sensitive
      const view = folded ? { lines: [tr("已隐藏 · 点开查看")] } : present(value, item.schema)
      const lines = view.lines.map(maskSecrets)
      const opened = expand.has(path)
      if (view.branch && (opened || query)) children(path, title, value as ObjectValue, depth + 1, item.schema)
      if (
        query &&
        !title.toLowerCase().includes(query) &&
        (folded || view.branch || !lines.some(v => v.toLowerCase().includes(query)))
      )
        continue
      const row = el("div", "tavern-state-item")
      row.style.setProperty("--level", String(query ? 0 : depth))
      const details = button("", undefined, "tavern-state-value")
      const key = el("strong", "", query ? title : label)
      if (!folded && pins.has(path)) key.append(el("small", "", tr("已置顶")))
      if (!folded && marks.has(path)) key.append(el("small", "tavern-state-mark", marks.get(path)))
      details.append(key)
      if (view.bar != null) {
        const bar = el("progress")
        bar.value = view.bar
        bar.setAttribute("aria-label", title)
        details.append(bar)
      }
      const display = el("span", view.style ? "tavern-state-" + view.style : "")
      for (const v of lines) display.append(el("span", "", v))
      details.append(display)
      details.onclick = () => inspect(item)
      row.append(details)
      if (view.branch && !query) {
        const toggle = button(opened ? "▾" : "▸", undefined, "tavern-state-toggle")
        toggle.setAttribute("aria-expanded", String(opened))
        toggle.setAttribute("aria-label", title)
        toggle.onclick = () => {
          if (opened) expand.delete(path)
          else expand.add(path)
          draw()
        }
        row.prepend(toggle)
      }
      fragment.append(row)
    }
    if (!fragment.childElementCount) fragment.append(el("p", "", tr("没有匹配的状态。")))
    rows.replaceChildren(fragment)
  }
  search.oninput = draw
  draw()
  tree.append(search, rows)
  return tree
}
