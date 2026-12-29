// SPDX-FileCopyrightText: 2026 Fei2411 and the DS Bot contributors
// SPDX-License-Identifier: Apache-2.0
// Adapted from dsh_ui_live_model.dart and dsh_ui_plugin_controls_model.dart.
// See THIRD_PARTY_NOTICES.md.
import { invalid, items, object, type Data } from "./dshUIFields"
import { compileFormula } from "./dshUIFormula"
import { lookup, record, type cardTemplate } from "./dshUILive"
import { hasChildren, hasSections, sectionsOf } from "./dshUILayoutData"

export type Draft = Map<string, unknown>
const controls = new Set([
  "slider",
  "stepper",
  "number",
  "rating",
  "toggle",
  "textField",
  "select",
  "segmented",
  "chips",
  "date",
  "time",
])

function binding(raw: unknown) {
  if (typeof raw !== "string") return
  const path = raw.startsWith("data.") ? raw.slice(5) : raw
  const parts = path.split(".")
  if (path.length > 251 || parts.length > 16) return
  if (
    parts.every(
      p => /^[A-Za-z_][A-Za-z0-9_-]{0,63}$/.test(p) && !["__proto__", "prototype", "constructor"].includes(p),
    )
  )
    return path
}

function write(data: Data, path: string, value: unknown) {
  const [key, ...rest] = path.split(".")
  if (!rest.length) {
    data[key] = value
    return
  }
  const prior = Object.hasOwn(data, key) ? data[key] : null
  const next = record(prior) ? { ...prior } : {}
  data[key] = next
  write(next, rest.join("."), value)
}

export function editedData(seed: Data, draft: Draft) {
  const data = { ...seed }
  for (const [path, value] of draft) write(data, path, value)
  return data
}

function untouched(node: Data) {
  if (node.type === "toggle") return false
  const slider = node.type === "slider"
  if ((!slider && node.type !== "stepper") || node.range === true) return
  const lo = node.min ?? (slider ? 0 : -1e9),
    hi = node.max ?? (slider ? 100 : 1e9)
  if (typeof lo === "number" && typeof hi === "number" && lo < hi && Number.isFinite(lo) && Number.isFinite(hi))
    return slider ? lo : Math.max(lo, Math.min(hi, 0))
}

// Only visit declared components, never objects read from the card's data.
export function bindInputs(card: ReturnType<typeof cardTemplate>) {
  const { seed, template, formulas, limits } = card
  const fields: Data[] = []
  const used = new Set([...Object.keys(seed), ...formulas.map(([name]) => name)])
  const bound: string[] = []
  function collect(node: Data, inForm = false) {
    if (typeof node.type === "string" && controls.has(node.type)) {
      if (fields.length === 32) throw invalid
      const key = binding(node.bind)
      if (key) {
        if (bound.some(other => key === other || key.startsWith(other + ".") || other.startsWith(key + ".")))
          throw invalid
        bound.push(key)
        used.add(key.split(".")[0])
      }
      node.bind = key
      fields.push(node)
    } else if (node.bind != null) throw invalid
    if (node.type === "form") {
      if (inForm) throw invalid
      // Chat forms always reply to this conversation. Plugin targets are ignored.
      delete node.submit
    }
    if (hasChildren(node.type)) {
      for (const child of items(node.children, limits.children))
        collect(object(child), inForm || node.type === "form")
    } else if (hasSections(node.type)) {
      for (const section of sectionsOf(node, limits.children))
        for (const child of section.children) collect(child, inForm)
    }
  }
  collect(template)
  let unnamed = 0
  for (const input of fields) {
    if (!input.bind) {
      while (used.has("_input" + unnamed)) unnamed++
      input.bind = "_input" + unnamed++
    }
    const key = input.bind as string
    let initial = lookup(seed, key.split("."))
    if (initial == null) {
      const value = input.value
      initial = record(value)
        ? typeof value["="] === "string"
          ? compileFormula(value["="], seed)?.()
          : null
        : value
      initial ??= untouched(input)
    }
    if (["select", "segmented", "chips"].includes(input.type as string)) {
      const convert = (v: unknown) => (typeof v === "number" ? String(v) : v)
      initial = Array.isArray(initial) ? initial.map(convert) : convert(initial)
    }
    if (initial != null) write(seed, key, initial)
    delete input.value
    // Live cards have no plugin endpoint and never dispatch change actions.
    delete input.onChange
  }
  return fields.length
}
