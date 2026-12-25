import { Quote, X } from "lucide"
import { tr } from "./i18n"
import { maskSecrets } from "./privacy"
import { el, icon, iconButton } from "./ui"
import "./quote.css"

export function normalizeQuote(raw: string) {
  const text = raw
    .replace(/\r\n?/g, "\n")
    .replace(/[ \t]+\n/g, "\n")
    .replace(/\n{3,}/g, "\n\n")
    .trim()
  // Match the mobile client's Unicode code-point limit without splitting a surrogate pair.
  let end = 0
  let count = 0
  for (const point of text) {
    if (++count > 1200) return text.slice(0, end).trimEnd() + "…"
    end += point.length
  }
  return text
}

export function withQuote(quote: string, text: string) {
  const passage = normalizeQuote(quote)
  if (!passage) return text
  const block = passage
    .split("\n")
    .map(line => (line ? "> " + line : ">"))
    .join("\n")
  return text.trim() ? block + "\n\n" + text.trim() : block
}

const marker = /^ {0,3}> ?/
export function splitQuote(text: string) {
  const plain = { quote: "", body: text }
  if (!marker.test(text)) return plain
  const lines = text.replace(/\r\n/g, "\n").split("\n")
  let i = 0
  const quoted: string[] = []
  while (i < lines.length && marker.test(lines[i])) quoted.push(lines[i++].replace(marker, ""))
  const quote = quoted.join("\n").trim()
  if (!quote) return plain
  while (i < lines.length && !lines[i].trim()) i++
  return { quote, body: lines.slice(i).join("\n").trimEnd() }
}

export function quoteLine(quote: string) {
  return quote
    .replace(/^\s{0,3}(?:#{1,6}|>+|[-*+]|\d+[.)])\s+/gm, "")
    .replace(/\*\*|__|\x60+|~~/g, "")
    .replace(/\s+/g, " ")
    .trim()
}

function preview(quote: string) {
  const text = maskSecrets(quoteLine(maskSecrets(quote)))
  const label = el("span", "quote-line", text)
  label.setAttribute("role", "note")
  label.setAttribute("aria-label", tr("引用：{0}", text))
  return label
}

export function quoteChip(quote: string, locked: boolean, remove: () => void) {
  const root = el("div", "quote-chip")
  const close = iconButton(tr("移除引用"), X)
  close.disabled = locked
  close.onclick = () => {
    if (root.isConnected) remove()
  }
  root.append(icon(Quote, 15), preview(quote), close)
  return root
}

// A user's words can follow an earlier quotation. Keep that quotation out
// of the next selection, while preserving the original text for copy.
export function userBubble(text: string) {
  const { quote, body } = splitQuote(text)
  const bubble = el("div", "plain")
  if (quote) bubble.append(preview(quote))
  const source = el("span", "quote-body", body)
  bubble.append(source)
  return { bubble, source, body }
}

export function quoteButton(source: HTMLElement, whole: string, quote: (text: string) => void) {
  const button = iconButton(tr("引用"), Quote)
  button.classList.add("quote-message")
  function selected() {
    const selection = window.getSelection()
    return selection &&
      !selection.isCollapsed &&
      source.contains(selection.anchorNode) &&
      source.contains(selection.focusNode)
      ? selection.toString().trim()
      : ""
  }
  // A touch on the button can collapse the selection before click fires.
  let passage = ""
  button.onpointerdown = () => {
    passage = selected()
  }
  button.onmousedown = event => event.preventDefault()
  button.onclick = event => {
    if (
      !button.isConnected ||
      button.closest("[hidden],[inert]") ||
      button.closest<HTMLElement>(".history")?.inert
    )
      return
    const text = (event.detail && passage) || selected() || whole
    passage = ""
    quote(text)
  }
  return button
}
