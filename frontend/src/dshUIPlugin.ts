// SPDX-FileCopyrightText: 2026 Fei2411 and the DS Bot contributors
// SPDX-License-Identifier: Apache-2.0
// Adapted from dsh_ui_plugin_model.dart and plugin_view.dart. See THIRD_PARTY_NOTICES.md.
import { tr } from "./i18n"
import { el, icon } from "./ui"
import { invalid, items, object, text, type Data } from "./dshUIFields"
import { pluginChart } from "./dshUIPluginChart"
import { compare, steps, table } from "./dshUI"
import { displayBlock, emptyBlock, tone } from "./dshUIDisplay"
import { inlinePicture } from "./dshUIInlinePicture"
import { layoutView } from "./dshUILayout"
import { hasSections, sectionLimit } from "./dshUILayoutData"
import { listIcon } from "./dshUIListIcons"
import { layoutFill, styleLayout, surface, type Shades } from "./dshUIStyle"
import { pluginText, pluginTypography } from "./dshUIPluginText"
import "./dshUIPlugin.css"

type Profile = "toolCard" | "panel"
const limits = {
  toolCard: { nodes: 40, depth: 6, children: 16, pictures: 8, spans: 64 },
  panel: { nodes: 120, depth: 8, children: 32, pictures: 24, spans: 256 },
}

// Bindings have already been projected by the host. Native plugin text is
// restricted, and cannot turn into an assistant card, link or reply control.
export function pluginView(raw: unknown, profile: Profile): HTMLElement | undefined {
  const budget = limits[profile]
  let count = 0
  let brokenChildren = 0
  try {
    const root = object(raw)
    const v2 = root.v === 2
    const accent = root.accent === "app" ? "#4b67b4" : root.accent
    const rich = { remaining: budget.spans, truncated: root.richTruncated === true }
    function render(node: Data, depth: number, background?: Shades): HTMLElement {
      if (depth > budget.depth || ++count > budget.nodes) throw invalid
      const child = (entry: Data) => render(entry, depth + 1, background)
      switch (node.type) {
        case "row":
        case "stack": {
          if (Array.isArray(node.children) && !node.children.length) return emptyBlock()
          if (v2) background = layoutFill(node.style, accent) ?? background
          const layout = el("div", node.type === "row" ? "dsh-ui-row" : "dsh-ui-stack")
          for (const entry of items(node.children, budget.children)) layout.append(child(object(entry)))
          return v2 ? styleLayout(layout, node.style, accent) : layout
        }
        case "text":
        case "callout": {
          const body = pluginText(node, accent, background, rich)
          if (!v2 && node.type === "callout") {
            body.classList.add("dsh-ui-callout")
            body.dataset.tone = tone(node.tone)
          }
          return body
        }
        case "metric":
          return displayBlock(
            v2 ? { ...node, style: pluginTypography(node, accent) } : node,
            accent,
            v2,
            background,
          )
        case "list":
        case "keyValue":
        case "progress":
          return displayBlock(node, accent, v2)
        case "chart": {
          const figure = pluginChart(node)
          if (figure) return figure
          // Like the SDK, reject a broken root or a group made entirely of placeholders.
          if (depth === 1) throw invalid
          if (depth === 2 && Array.isArray(root.children)) {
            brokenChildren++
            if (brokenChildren === root.children.length) throw invalid
          }
          return el("small", "dsh-ui-incomplete", tr("图表无法显示"))
        }
        case "table":
          return table(node)
        case "steps":
        case "compare":
          if (Array.isArray(node.items) && !node.items.length) return emptyBlock()
          return node.type === "steps" ? steps(node) : compare(node)
        case "image":
          return picture(node)
      }
      if (!v2) throw invalid
      if (node.type === "grid" || node.type === "collapsible" || hasSections(node.type)) {
        if (hasSections(node.type)) count += items(node.items, sectionLimit(node.type)).length
        if (count > budget.nodes) throw invalid
        return layoutView(node, budget.children, child).view
      }
      switch (node.type) {
        case "badge":
        case "tag":
        case "codeBlock":
        case "divider":
        case "spacer":
          return displayBlock(node, root.accent)
        case "avatar":
          return picture({ src: node.src, alt: node.alt, aspect: 1 }, true)
        case "gallery":
          return gallery(node, budget.pictures)
        case "emptyState": {
          const state = el("div", "dsh-ui-empty-state")
          state.append(icon(listIcon(node.icon), 24), el("strong", "", text(node.title, 40)))
          if (node.message != null) state.append(el("small", "muted", text(node.message, 120)))
          return state
        }
        default:
          throw invalid
      }
    }

    const view = el("section", "markdown dsh-ui-card dsh-plugin-view")
    if (v2) view.classList.add("dsh-plugin-v2")
    if (profile === "toolCard") view.append(el("small", "muted", tr("插件") + " · " + tr("只读")))
    if (root.title && root.type !== "emptyState") view.append(el("strong", "dsh-ui-title", text(root.title, 80)))
    view.append(render(root, 1, v2 ? surface : undefined))
    if (v2 && rich.truncated) view.append(el("small", "dsh-ui-incomplete", tr("富文本超出上限，已截断")))
    if (v2 && root.invalidFormula === true) view.append(el("small", "dsh-ui-incomplete", tr("公式无效或超出上限")))
    return view
  } catch {
    // Keep the ordinary tool result available when the plugin card is malformed.
    return
  }
}

function picture(raw: Data, avatar = false) {
  const figure = inlinePicture(raw) ?? el("figure", "dsh-ui-picture")
  const unavailable = () => el("span", "muted", text(raw.alt ?? "") || tr("图片无法显示"))
  const image = figure.querySelector("img")
  if (image) {
    image.onerror = () => image.replaceWith(unavailable())
  } else {
    figure.append(unavailable())
    if (raw.caption != null) figure.append(el("figcaption", "", text(raw.caption)))
  }
  if (avatar) figure.classList.add("dsh-plugin-avatar")
  if (typeof raw.aspect === "number" && raw.aspect >= 0.25 && raw.aspect <= 4)
    figure.style.setProperty("--picture-aspect", String(raw.aspect))
  return figure
}

function gallery(raw: Data, limit: number) {
  if (Array.isArray(raw.items) && !raw.items.length) return emptyBlock()
  const group = el("div", "dsh-plugin-gallery")
  const columns = raw.columns
  if (typeof columns === "number" && Number.isInteger(columns) && columns >= 2 && columns <= 4)
    group.style.setProperty("--picture-columns", String(columns))
  const aspect = typeof raw.aspect === "number" && raw.aspect >= 0.5 && raw.aspect <= 2 ? raw.aspect : 1
  for (const item of items(raw.items, limit)) {
    const { src, alt, caption } = object(item)
    group.append(picture({ src, alt, aspect, caption: caption == null ? undefined : text(caption, 40) }))
  }
  return group
}
