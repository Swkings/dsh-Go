// SPDX-FileCopyrightText: 2026 Fei2411 and the DS Bot contributors
// SPDX-License-Identifier: Apache-2.0
// Adapted from dsh_ui_dialect_genui.dart. See THIRD_PARTY_NOTICES.md.
import { el } from "./ui"
import { invalid, text } from "./dshUIFields"
import { checkDepth, record } from "./dshUILive"
import { styleLayout } from "./dshUIStyle"
import { inlinePicture } from "./dshUIInlinePicture"
import { rows, str } from "./dshUIDialectData"
import { accent, dialectBlock, words, web, type Views } from "./dshUIDialectBlocks"

// Bare quiz, plot, inputs and tables already have native implementations.
const dialectTypes = new Set([
  "col",
  "grid",
  "card",
  "carousel",
  "divider",
  "spacer",
  "arrow",
  "hero",
  "stat",
  "badge",
  "progress",
  "list",
  "keyvalue",
  "avatar",
  "image",
  "image-group",
  "audio",
  "video",
  "timeline",
  "file-tree",
  "breadcrumb",
  "diff",
  "json",
  "code",
  "icon",
  "blocks",
  "echart",
  "button",
  "input",
  "checkbox",
  "radio",
  "switch",
  "textarea",
  "tabs",
  "accordion",
  "copy",
  "link",
  "submit",
  "svg",
  "mermaid",
  "diagram",
  "scene3d",
  "map",
])
function distinct(raw: unknown): raw is { type: string } {
  return record(raw) && raw.v !== 2 && typeof raw.type === "string" && dialectTypes.has(raw.type)
}

function recognizes(raw: unknown) {
  if (Array.isArray(raw)) {
    // A submit item in a native checklist/timer array must still invalidate the
    // whole block. Do not switch dialects based only on a trailing action.
    return raw.some(item => distinct(item) && item.type !== "submit" && item.type !== "button")
  }
  if (!record(raw) || raw.v === 2) return false
  if (raw.type == null) return Array.isArray(raw.items)
  switch (raw.type) {
    case "text":
    case "callout":
      return typeof raw.content === "string" && raw.text == null
    case "row":
      return Array.isArray(raw.items) && raw.children == null
    case "steps":
      return Array.isArray(raw.steps) && raw.items == null
    case "chart":
      return (
        raw.categories == null &&
        (raw.kind == null ||
          (typeof raw.kind === "string" && ["line", "bar", "bars", "donut", "pie"].includes(raw.kind))) &&
        rows(raw.data).some(d => record(d) && d.label != null)
      )
    case "table":
      return rows(raw.types).includes("index")
    default:
      return distinct(raw)
  }
}

function grid(group: HTMLElement, columns: unknown) {
  const count = typeof columns === "number" ? Math.min(4, Math.max(1, Math.trunc(columns))) : 2
  group.className = "dsh-ui-dialect-grid"
  group.style.setProperty("--cell-width", "calc((100% - " + (count - 1) * 10 + "px) / " + count + ")")
}

// Untrusted genui components never enter the app's binding/calculation or
// reply paths. Only map declared display fields to the shared read-only views.
export function dialectCard(raw: unknown, views: Views) {
  if (!recognizes(raw)) return
  checkDepth(raw, 1)
  let count = 1
  function children(parent: HTMLElement, list: unknown, depth: number) {
    for (const entry of rows(list)) {
      const child = render(entry, depth)
      if (!child) continue
      const prev = parent.lastElementChild
      if (
        child.classList.contains("dsh-ui-web") &&
        prev?.classList.contains("dsh-ui-web") &&
        prev.textContent === child.textContent
      )
        continue
      parent.append(child)
      if (parent.childElementCount > 32) throw invalid
    }
  }
  function render(entry: unknown, depth: number): HTMLElement | undefined {
    if (depth > 8 || ++count > 120) throw invalid
    if (typeof entry === "string") return entry.trim() ? words(entry) : undefined
    if (!record(entry) || typeof entry.type !== "string") return
    const { type } = entry
    const title = str(entry.title)
    const list = rows(entry.items)
    const color = accent(entry.tone)
    const group = el("div", "dsh-ui-stack")
    switch (type) {
      case "card":
      case "col":
      case "row":
      case "grid": {
        if (type === "card") {
          const eyebrow = str(entry.eyebrow)
          if (eyebrow) group.append(words(eyebrow, { size: "caption" }, true))
          if (title) group.append(words(title, { weight: "semibold" }))
        }
        children(group, list, depth + 1)
        if (!group.childElementCount) return
        if (type === "card") {
          const tint =
            typeof entry.accent === "string" && /^#[\da-f]{6}$/i.test(entry.accent) ? entry.accent : color
          return styleLayout(group, { card: tint ? "tinted" : "surface", background: tint, gap: "M" })
        }
        if (
          type === "row" ||
          (type === "grid" && Array.from(group.children).every(c => c.classList.contains("dsh-ui-metric")))
        ) {
          group.className = "dsh-ui-row"
          const columns = list.map(c =>
            record(c) && c.type === "col" && typeof c.width === "number"
              ? Math.max(1, Math.min(12, Math.round(c.width * 0.12)))
              : null,
          )
          return styleLayout(group, { columns })
        }
        if (type === "grid") grid(group, entry.cols)
        return group
      }
      case "tabs":
      case "accordion":
      case "carousel": {
        const sections = type === "tabs" ? rows(entry.tabs) : list
        for (const [i, section] of sections.slice(0, 8).entries()) {
          if (!record(section)) continue
          if (++count > 120) throw invalid
          const body = el("div", "dsh-ui-stack")
          children(body, type === "carousel" ? [section] : section.items, depth + 1)
          if (!body.childElementCount) continue
          const details = el("details")
          details.open = type !== "accordion" && !group.childElementCount
          details.append(
            el("summary", "", text(str(type === "tabs" ? section.label : section.title) ?? String(i + 1))),
            body,
          )
          group.append(details)
        }
        if (group.childElementCount) return group
        return
      }
      case "image":
        return inlinePicture(entry) ?? web(type)
      case "image-group": {
        const pictures = list
          .filter(record)
          .filter(item => typeof item.src === "string" && item.src.startsWith("data:image/"))
          .slice(0, 24)
          .map(inlinePicture)
          .filter(pic => pic != null)
        if (!pictures.length) return web(type)
        if (title) group.append(words(title, { weight: "semibold" }))
        const gallery = el("div")
        grid(gallery, 3)
        gallery.append(...pictures)
        group.append(gallery)
        return group
      }
      default:
        return dialectBlock(type, entry, views)
    }
  }
  const root = el("section", "dsh-ui-card dsh-ui-dialect")
  const stack = el("div", "dsh-ui-stack")
  const envelope = record(raw) && raw.type == null ? raw : undefined
  if (envelope?.title != null) root.append(el("strong", "dsh-ui-title", text(envelope.title, 80)))
  children(stack, envelope ? envelope.items : Array.isArray(raw) ? raw : [raw], 2)
  if (!stack.childElementCount) throw invalid
  root.append(stack)
  return root
}
