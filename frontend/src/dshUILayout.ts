// SPDX-FileCopyrightText: 2026 Fei2411 and the DS Bot contributors
// SPDX-License-Identifier: Apache-2.0
// Adapted from dsh_ui_plugin_controls.dart. See THIRD_PARTY_NOTICES.md.
import { ChevronDown } from "lucide"
import { invalid, items, object, text, type Data } from "./dshUIFields"
import { sectionsOf } from "./dshUILayoutData"
import { sequenceView } from "./dshUISequence"
import { tr } from "./i18n"
import { button, el, icon } from "./ui"
import "./dshUILayout.css"

export type LayoutState = { page: number; open: Set<number> }
type Info = { columns: number; labels: string[]; name: string }
let serial = 0

// Only native layouts owned by this form may reveal their panels. The form
// still rejects any hidden or inert field at both preview and confirmation.
const reviews = new WeakMap<Element, (enabled: boolean) => void>()

export function reviewSections(body: Element, enabled: boolean) {
  for (const layout of body.querySelectorAll(".dsh-ui-tabs,.dsh-ui-folds,.dsh-ui-carousel")) {
    if (layout.querySelector(".dsh-ui-input")) reviews.get(layout)?.(enabled)
  }
}

export function layoutView(
  node: Data,
  limit: number,
  render: (child: Data) => HTMLElement,
  previous?: LayoutState,
) {
  const state = {
    page: previous?.page ?? 0,
    open: new Set(previous?.open ?? (node.expanded === true ? [0] : [])),
  }
  const info: Info = { columns: 2, labels: [], name: "" }
  if (node.type === "grid") {
    const view = el("div", "dsh-ui-cell-grid")
    for (const child of items(node.children, limit)) {
      const cell = el("div", "dsh-ui-cell")
      cell.append(render(object(child)))
      view.append(cell)
    }
    if (typeof node.columns === "number" && Number.isInteger(node.columns))
      info.columns = Math.max(1, Math.min(4, node.columns))
    const update = (value: Info) => view.style.setProperty("--dsh-columns", String(value.columns))
    update(info)
    return { view, state, info, update }
  }

  const tabs = node.type === "tabs"
  const sections =
    node.type === "collapsible"
      ? [{ label: node.label || tr("详情"), children: items(node.children, limit).map(object) }]
      : sectionsOf(node, limit)
  info.labels = sections.map(({ label }) => {
    if (typeof label !== "string" || !label) throw invalid
    return text(label)
  })
  if (node.type === "timeline" || node.type === "carousel") {
    const sequence = sequenceView(
      node.type,
      state,
      sections.map(section => section.children.map(render)),
    )
    const update = (value: Info) => sequence.update(value.labels)
    update(info)
    if (sequence.review) reviews.set(sequence.view, sequence.review)
    return { view: sequence.view, state, info, update }
  }
  const view = el("div", tabs ? "dsh-ui-tabs" : "dsh-ui-folds")
  let reviewing = false
  const bar = el("div", "dsh-ui-tablist")
  if (tabs) {
    bar.setAttribute("role", "tablist")
    view.append(bar)
    info.name = text(node.label ?? node.title ?? "")
  }
  const panels = sections.map(({ children }, i) => {
    const heading = button("", undefined, tabs ? "dsh-ui-tab" : "dsh-ui-fold")
    const caption = el("span")
    heading.append(caption)
    const content = el("div", "dsh-ui-stack dsh-ui-panel-body")
    heading.id = "dsh-section-" + ++serial
    content.id = heading.id + "-body"
    heading.setAttribute("aria-controls", content.id)
    content.setAttribute("aria-labelledby", heading.id)
    content.setAttribute("role", tabs ? "tabpanel" : "region")
    if (tabs) {
      heading.setAttribute("role", "tab")
      content.tabIndex = 0
      bar.append(heading)
      heading.onkeydown = e => {
        if (e.altKey || e.ctrlKey || e.metaKey) return
        const count = sections.length
        switch (e.key) {
          case "ArrowLeft":
            select((i + count - 1) % count)
            break
          case "ArrowRight":
            select((i + 1) % count)
            break
          case "Home":
            select(0)
            break
          case "End":
            select(count - 1)
            break
          default:
            return
        }
        e.preventDefault()
      }
    } else {
      heading.append(icon(ChevronDown, 16))
      view.append(heading)
    }
    heading.onclick = () => select(i)
    for (const child of children) content.append(render(child))
    view.append(content)
    const title = el("h4", "dsh-ui-section-title")
    title.id = heading.id + "-title"
    return { heading, caption, content, title }
  })
  function select(index: number) {
    if (reviewing || !view.isConnected || view.closest("[hidden],[inert]")) return
    if (tabs) state.page = index
    else if (!state.open.delete(index)) state.open.add(index)
    visibility()
    panels[index].heading.focus()
  }
  function visibility() {
    panels.forEach(({ heading, content }, i) => {
      const visible = tabs ? state.page === i : state.open.has(i)
      content.hidden = !reviewing && !visible
      heading.setAttribute(tabs ? "aria-selected" : "aria-expanded", String(visible))
      if (tabs) heading.tabIndex = visible ? 0 : -1
    })
  }
  reviews.set(view, enabled => {
    if (enabled === reviewing) return
    reviewing = enabled
    bar.hidden = enabled
    panels.forEach(({ heading, caption, content, title }, i) => {
      heading.hidden = enabled
      if (enabled) {
        title.textContent = caption.textContent
        content.prepend(title)
      } else {
        title.remove()
        // Keep the first invalid field, or the current edit, in view.
        if (content.contains(document.activeElement)) {
          if (tabs) state.page = i
          else state.open.add(i)
        }
      }
      content.setAttribute("aria-labelledby", enabled ? title.id : heading.id)
      if (tabs) {
        content.setAttribute("role", enabled ? "region" : "tabpanel")
        content.tabIndex = enabled ? -1 : 0
      }
    })
    visibility()
  })
  function update(value: Info) {
    if (tabs && value.name) bar.setAttribute("aria-label", value.name)
    else bar.removeAttribute("aria-label")
    panels.forEach(({ caption }, i) => {
      caption.textContent = value.labels[i]
    })
  }
  update(info)
  visibility()
  return { view, state, info, update }
}
