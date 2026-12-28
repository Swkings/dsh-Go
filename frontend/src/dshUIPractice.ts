import type { Data } from "./dshUIFields"
import { checklistLimit, question, tasks } from "./dshUIPracticeData"
import { tr } from "./i18n"
import { button, el, markdown } from "./ui"
import "./dshUIPractice.css"

export type PickState = { picked: Set<number>; checked: boolean }

export function quiz(raw: Data, prior?: PickState) {
  const { title, labels, answers, explain } = question(raw)
  const state = { picked: new Set(prior?.picked), checked: prior?.checked ?? false }
  const multi = answers.size > 1
  const view = el("div", "dsh-ui-quiz")
  view.setAttribute("role", "group")
  view.setAttribute("aria-label", title)
  view.append(el("strong", "", title))
  if (multi) view.append(el("small", "", tr("选出所有正确的")))
  const check = button(tr("核对答案"), undefined, "primary dsh-ui-check")
  const verdict = el("div", "dsh-ui-verdict")
  verdict.setAttribute("role", "status")
  const retry = button(tr("再试一次"), undefined, "dsh-ui-retry")
  const choices = labels.map((label, i) => {
    const choice = button("", undefined, "dsh-ui-option")
    const badge = el("span")
    badge.setAttribute("aria-hidden", "true")
    choice.append(badge, el("span", "", label))
    choice.onclick = () => {
      if (state.checked) return
      if (state.picked.has(i)) state.picked.delete(i)
      else state.picked.add(i)
      if (multi) update()
      else grade()
    }
    view.append(choice)
    return { choice, badge }
  })
  view.append(check, verdict, retry)
  function grade() {
    if (state.checked || !state.picked.size) return
    state.checked = true
    update()
    retry.focus({ preventScroll: true })
  }
  function update() {
    const { picked, checked } = state
    choices.forEach(({ choice, badge }, i) => {
      const right = checked && answers.has(i)
      const wrong = checked && picked.has(i) && !right
      const hint = right ? tr("答对了") : wrong ? tr("再想想") : ""
      choice.disabled = checked
      choice.setAttribute("aria-label", hint ? labels[i] + " · " + hint : labels[i])
      choice.setAttribute("aria-pressed", String(picked.has(i)))
      choice.dataset.tone = right ? "good" : wrong ? "bad" : checked ? "muted" : picked.has(i) ? "info" : ""
      badge.textContent = right ? "✓" : wrong ? "×" : String.fromCharCode(65 + i)
    })
    check.hidden = !multi || checked || !picked.size
    retry.hidden = !checked
    verdict.replaceChildren()
    if (!checked) return
    const correct = labels.filter((_, i) => answers.has(i))
    const right = picked.size === answers.size && [...picked].every(i => answers.has(i))
    const result = el("strong", "", right ? tr("答对了") : tr("正确答案：{0}", correct.join(" · ")))
    result.dataset.tone = right ? "good" : "warn"
    verdict.append(result)
    if (explain.trim()) verdict.append(markdown(explain))
  }
  check.onclick = grade
  retry.onclick = () => {
    state.checked = false
    state.picked.clear()
    update()
    choices[0].choice.focus({ preventScroll: true })
  }
  update()
  return { view, state }
}

export function checklist(raw: Data, prior?: PickState) {
  const { title, rows, truncated } = tasks(raw)
  const state = { picked: new Set(prior?.picked), checked: false }
  const view = el("div", "dsh-ui-checklist")
  const head = el("div")
  const label = el("strong")
  const clear = button(tr("清空勾选"), undefined, "dsh-ui-clear")
  const count = el("output")
  const progress = el("progress")
  progress.max = rows.length
  progress.setAttribute("aria-hidden", "true")
  head.append(label, clear, count)
  view.append(head, progress)
  const inputs = rows.map(({ label, detail, done }, i) => {
    const line = el("label")
    const input = el("input")
    input.type = "checkbox"
    if (!prior && done) state.picked.add(i)
    input.checked = state.picked.has(i)
    input.onchange = () => {
      if (input.checked) state.picked.add(i)
      else state.picked.delete(i)
      update()
    }
    const item = el("span")
    item.append(el("span", "", label))
    if (detail) item.append(el("small", "", detail))
    line.append(input, item)
    view.append(line)
    return input
  })
  if (truncated) view.append(el("small", "", tr("只显示前 {0} 项", checklistLimit)))
  function update() {
    const done = state.picked.size
    const all = done === rows.length
    label.textContent = title || (all ? tr("全部完成") : "")
    count.textContent = done + "/" + rows.length
    count.dataset.tone = all ? "good" : "info"
    progress.value = done
    clear.hidden = !done
  }
  clear.onclick = () => {
    state.picked.clear()
    for (const input of inputs) input.checked = false
    update()
    inputs[0].focus({ preventScroll: true })
  }
  update()
  return { view, state }
}
