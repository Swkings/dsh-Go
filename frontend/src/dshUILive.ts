// SPDX-FileCopyrightText: 2026 Fei2411 and the DS Bot contributors
// SPDX-License-Identifier: Apache-2.0
// Adapted from dsh_ui_bind.dart, dsh_ui_live_model.dart and dsh_ui_plugin_formula.dart.
// See THIRD_PARTY_NOTICES.md.
import { invalid, object, text, type Data } from "./dshUIFields"
import { compileFormula } from "./dshUIFormula"
import { hasChildren, hasSections, limitsFor, sectionsOf } from "./dshUILayoutData"

export function record(value: unknown): value is Data {
  return !!value && typeof value === "object" && !Array.isArray(value)
}

export function lookup(data: Data, parts: (string | number)[]) {
  let value: unknown = data
  for (const key of parts) {
    if (Array.isArray(value)) {
      if (!/^\d+$/.test(String(key))) return
      value = value[Number(key)]
    } else {
      if (!record(value) || !Object.hasOwn(value, key)) return
      value = value[key]
    }
  }
  return value
}

function binding(data: Data, path: string) {
  if (!path.startsWith("data")) return
  const part = /\.([^.\[\]]+)|\[(\d+)\]/y
  const parts: (string | number)[] = []
  part.lastIndex = 4
  while (part.lastIndex < path.length) {
    const segment = part.exec(path)
    if (!segment || parts.length >= 16) return
    parts.push(segment[1] ?? Number(segment[2]))
  }
  return lookup(data, parts)
}

function format(value: number, spec: Data) {
  const digits = spec.digits
  let body: string
  if (typeof digits === "number" && Number.isInteger(digits) && digits >= 0 && digits <= 6) {
    body = value.toFixed(digits).replace(/^-0(?=\.0*$|$)/, "0")
    if (Math.abs(value) >= 1000 && !body.includes("e")) {
      const [whole, fraction] = body.split(".")
      body = whole.replace(/\B(?=(\d{3})+(?!\d))/g, ",") + (fraction ? "." + fraction : "")
    }
  } else body = text(value)
  const part = (value: unknown) => (typeof value === "string" && value.length <= 12 ? value : "")
  return part(spec.prefix) + body + part(spec.suffix)
}

export function checkDepth(raw: unknown, depth: number) {
  if (depth > 64) throw invalid
  if (raw && typeof raw === "object") for (const child of Object.values(raw)) checkDepth(child, depth + 1)
}

export function cardTemplate(raw: Data) {
  checkDepth(raw, 1)
  const { data, calc, ...template } = raw
  // Chart data arrays are series, not the live card's variable dictionary.
  if (Array.isArray(data)) {
    if (raw.type !== "chart" || calc != null) throw invalid
    template.data = data
  }
  const seed = data == null || Array.isArray(data) ? {} : object(data)
  const steps = Object.entries(calc == null ? {} : object(calc))
  if (steps.length > 24) throw invalid
  const formulas = steps.map(([name, source]) => {
    if (!/^[A-Za-z_][A-Za-z0-9_]{0,63}$/.test(name) || typeof source !== "string") throw invalid
    return [name, source] as const
  })
  return { template, seed, formulas, limits: limitsFor(template) }
}

export function resolveCard(
  card: ReturnType<typeof cardTemplate>,
  seed = card.seed,
  draft?: Map<string, unknown>,
) {
  const data: Data = Object.assign(Object.create(null), seed)
  let incomplete = false
  function evaluate(source: unknown) {
    const expression = typeof source === "string" && compileFormula(source, data)
    if (!expression) throw invalid
    const value = expression()
    if (value === null) incomplete = true
    return value
  }
  for (const [name, source] of card.formulas) {
    const result = evaluate(source)
    // A failed calculation still shadows the seed of the same name.
    if (result === null) delete data[name]
    else data[name] = result
  }

  function resolve(raw: unknown): unknown {
    if (Array.isArray(raw)) return raw.map(resolve)
    if (!record(raw)) return raw
    const keys = Object.keys(raw)
    if (keys.length === 1 && typeof raw.$ === "string") {
      const value = binding(data, raw.$)
      if (value == null) incomplete = true
      // Return the actual JSON value. Never walk it as another template.
      return value ?? "—"
    }
    if (Object.hasOwn(raw, "=") && keys.every(k => ["=", "digits", "prefix", "suffix"].includes(k))) {
      const value = evaluate(raw["="])
      return value == null ? "—" : keys.length === 1 ? value : format(value, raw)
    }
    if (record(raw.type)) throw invalid
    return Object.fromEntries(keys.map(key => [key, resolve(raw[key])]))
  }

  // Only declared components can become interactive. Binding a data array
  // into a chart is valid, converting it into a row of components is not.
  function component(node: Data): Data {
    if (typeof node.type !== "string" || node.action != null || node.calc != null) throw invalid
    if (hasSections(node.type)) {
      const { items, ...fields } = node
      return {
        ...object(resolve(fields)),
        items: sectionsOf(node, card.limits.children).map(section => ({
          label: resolve(section.label),
          children: section.children.map(component),
        })),
      }
    }
    if (!hasChildren(node.type)) {
      const fields = object(resolve(node))
      if (typeof node.bind === "string") fields.value = draft?.get(node.bind) ?? lookup(data, node.bind.split("."))
      return fields
    }
    const { children, ...fields } = node
    const list = Array.isArray(children) ? children : object(children).item
    if (!Array.isArray(list)) throw invalid
    return { ...object(resolve(fields)), children: list.map(child => component(object(child))) }
  }
  const root = component(card.template)
  return { root, data, incomplete, limits: card.limits }
}
