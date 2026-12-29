// SPDX-FileCopyrightText: 2026 Fei2411 and the DS Bot contributors
// SPDX-License-Identifier: Apache-2.0
// Adapted from dsh_ui_plugin_controls_model.dart and dsh_ui_plugin_model.dart.
// See THIRD_PARTY_NOTICES.md.
import { invalid, items, object, type Data } from "./dshUIFields"

export function limitsFor(template: Data) {
  return template.v === 2 ? { depth: 8, nodes: 80, children: 24 } : { depth: 6, nodes: 40, children: 16 }
}

export function hasSections(type: unknown) {
  return type === "tabs" || type === "accordion" || type === "carousel" || type === "timeline"
}

export const sectionLimit = (type: unknown) => (type === "timeline" ? 24 : 8)

export function hasChildren(type: unknown) {
  return type === "stack" || type === "row" || type === "form" || type === "grid" || type === "collapsible"
}

// Section headers are structural. Never materialize controls from bound data,
// even if a data array happens to contain valid-looking component shapes.
export function sectionsOf(node: Data, limit: number) {
  if (!Array.isArray(node.items)) throw invalid
  return items(node.items, sectionLimit(node.type)).map(raw => {
    const section = object(raw)
    const children = section.children ?? []
    if (!Array.isArray(children) || children.length > limit) throw invalid
    return { label: section.label, children: children.map(object) }
  })
}
