// SPDX-FileCopyrightText: 2026 Fei2411 and the DS Bot contributors
// SPDX-License-Identifier: Apache-2.0
// Adapted from dsh_ui_plugin_controls.dart. See THIRD_PARTY_NOTICES.md.
import { ChevronLeft, ChevronRight } from "lucide"
import type { LayoutState } from "./dshUILayout"
import { tr } from "./i18n"
import { el, iconButton } from "./ui"
import "./dshUISequence.css"

export function sequenceView(kind: "carousel" | "timeline", state: LayoutState, sections: HTMLElement[][]) {
  const headings = sections.map(() => el("h4", "dsh-ui-section-title"))
  function updateHeadings(labels: string[]) {
    headings.forEach((heading, i) => {
      heading.textContent = labels[i]
    })
  }
  if (kind === "timeline") {
    const view = el("ol", "dsh-ui-section-timeline")
    view.setAttribute("role", "list")
    sections.forEach((children, i) => {
      const entry = el("li")
      const marker = el("span", "", String(i + 1))
      marker.setAttribute("aria-hidden", "true")
      const column = el("div", "dsh-ui-stack")
      column.append(headings[i], ...children)
      entry.append(marker, column)
      view.append(entry)
    })
    return { view, update: updateHeadings }
  }

  // Every page stays mounted, including edits in another page and the
  // existing reply controls. Only the user advances the carousel.
  const view = el("div", "dsh-ui-carousel")
  const pages = sections.map((children, i) => {
    const page = el("section", "dsh-ui-stack dsh-ui-panel-body")
    page.append(headings[i], ...children)
    view.append(page)
    return page
  })
  const pager = el("div", "dsh-ui-pager")
  const back = iconButton(tr("上一页"), ChevronLeft)
  const next = iconButton(tr("下一页"), ChevronRight)
  const marker = el("span", "dsh-ui-dots")
  marker.setAttribute("aria-hidden", "true")
  marker.append(...pages.map(() => el("i")))
  const count = el("span", "dsh-ui-position")
  count.setAttribute("role", "status")
  count.setAttribute("aria-atomic", "true")
  pager.append(back, marker, count, next)
  view.append(pager)
  function position() {
    count.textContent = state.page + 1 + " / " + pages.length
    count.setAttribute("aria-label", headings[state.page].textContent + " · " + count.textContent)
  }
  function show() {
    pages.forEach((page, i) => {
      page.hidden = !pager.hidden && i !== state.page
      marker.children[i].classList.toggle("current", i === state.page)
    })
    back.disabled = state.page === 0
    next.disabled = state.page === pages.length - 1
    position()
  }
  function move(from: HTMLButtonElement) {
    if (!view.isConnected || from.disabled || from.closest("[hidden],[inert]")) return
    state.page += from === next ? 1 : -1
    show()
    const focus = from.disabled ? (from === next ? back : next) : from
    focus.focus()
  }
  back.onclick = () => move(back)
  next.onclick = () => move(next)
  function review(enabled: boolean) {
    if (pager.hidden === enabled) return
    pager.hidden = enabled
    if (!enabled) {
      const index = pages.findIndex(page => page.contains(document.activeElement))
      if (index !== -1) state.page = index
    }
    show()
  }
  show()
  return {
    view,
    review,
    update(labels: string[]) {
      updateHeadings(labels)
      position()
    },
  }
}
