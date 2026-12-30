import type { Answer, Question } from "./api"
import { tr } from "./i18n"
import { maskSecrets } from "./privacy"
import { button, el, markdown } from "./ui"

export interface QuestionDraft {
  sessionId: string
  answers: (Answer & { open: boolean })[]
}

export function literal(text: string) {
  return maskSecrets(text)
    .replace(/(--(?:api[-_]key|token|password|passwd|secret)\s+)(?:"(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*'|\S+)/gi, "$1••••••")
    .replace(/[\u0000-\u0009\u000b-\u001f\u007f\u200b-\u200f\u202a-\u202e\u2060-\u206f\ufeff]/g, c =>
      "\\u" + c.charCodeAt(0).toString(16).padStart(4, "0"),
    )
}

// The schedule Host sends a warning and a JSON object. Preserve unknown
// fields and render decoded instructions literally, including real line feeds.
function scheduleBody(text: string) {
  const body = el("div", "schedule-question")
  body.tabIndex = 0
  const split = text.lastIndexOf("\n\n")
  if (split >= 0) {
    try {
      const details = JSON.parse(maskSecrets(text.slice(split + 2)))
      if (details && typeof details === "object" && !Array.isArray(details)) {
        body.append(literal(text.slice(0, split)), scheduleValue(details))
        return body
      }
    } catch {
      // Unrecognized Host formats still need to be reviewed in full.
    }
  }
  body.textContent = literal(text)
  return body
}

function scheduleValue(value: unknown): HTMLElement {
  if (value && typeof value === "object" && Object.keys(value).length) {
    const list = el("dl")
    for (const [key, item] of Object.entries(value)) {
      const content = el("dd")
      content.append(scheduleValue(item))
      list.append(el("dt", "", Array.isArray(value) ? "[" + key + "]" : literal(key).replaceAll("\n", "\\n")), content)
    }
    return list
  }
  return el("span", "", typeof value === "string" ? literal(value) : JSON.stringify(value))
}

export function question(
  form: HTMLFormElement,
  item: Question,
  index: number,
  purpose: string | undefined,
  draft: QuestionDraft | undefined,
  changed: () => void,
) {
  const schedule = purpose === "schedule-authorization" && item.id.startsWith("dsh-go-schedule-authorization-")
  const explicit = schedule || item.intent?.kind === "approval"
  const section = el("fieldset")
  if (schedule) {
    section.append(el("legend", "", literal(item.header || "")), scheduleBody(item.question))
  } else section.append(el("legend", "", literal(item.question)))
  if (item.detail)
    section.append(explicit ? el("div", "question-detail", literal(item.detail)) : markdown(maskSecrets(item.detail)))

  // Only ordinary answers can be restored. Never turn a conditional draft
  // into an unconditional permission by stripping its text.
  const saved = draft?.answers[index]
  const previous = !explicit && saved?.id === item.id ? saved : undefined
  const custom = explicit ? undefined : el("input")
  const options = item.options ?? []
  const inputs = options.map(option => {
    const label = el("label")
    const input = el("input")
    input.type = !explicit && item.multiSelect ? "checkbox" : "radio"
    input.name = "choice-" + index
    input.checked = previous?.selected.includes(option.label) ?? false
    input.onchange = save
    label.append(input, literal(option.label))
    if (option.description) label.append(el("small", "", literal(option.description)))
    section.append(label)
    return input
  })
  const toggle = custom && options.length ? button("", undefined, "question-custom") : undefined
  if (custom) {
    custom.value = previous?.custom ?? ""
    custom.oninput = save
    if (toggle) {
      custom.hidden = !previous?.open
      toggle.setAttribute("aria-expanded", String(!custom.hidden))
      toggle.onclick = () => {
        custom.hidden = !custom.hidden
        toggle.setAttribute("aria-expanded", String(!custom.hidden))
        if (!custom.hidden) custom.focus()
        save()
      }
      section.append(toggle)
    }
    section.append(custom)
  }
  form.append(section)

  function read(): Answer {
    return {
      id: item.id,
      selected: options.filter((_, i) => inputs[i].checked).map(option => option.label),
      custom: custom && !custom.hidden ? custom.value.trim() || undefined : undefined,
    }
  }
  function save() {
    if (draft && custom) draft.answers[index] = { ...read(), custom: custom.value, open: !custom.hidden }
    changed()
  }
  return {
    section,
    explicit,
    read,
    relabel() {
      if (!custom) return
      custom.placeholder = options.length ? tr("其他回答") : tr("输入回答")
      if (toggle) toggle.textContent = custom.placeholder
      custom.setAttribute("aria-label", custom.placeholder)
    },
  }
}
