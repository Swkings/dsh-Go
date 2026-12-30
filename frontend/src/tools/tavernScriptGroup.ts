import type { Script } from "../../bindings/github.com/Swkings/dsh-Go/internal/tavern/models"
import { tr } from "../i18n"
import { maskSecrets } from "../privacy"
import { button, el } from "../ui"
import { row } from "./common"

export type ScriptChoice = { script: Script; title: string; source: string }
export type ScriptGroup = { choices: ScriptChoice[]; resume: boolean }

export function scriptGroupPicker(
  list: HTMLElement,
  continuation: string[] | null | undefined,
  review: (group: ScriptGroup) => void,
) {
  const candidates: { choice: ScriptChoice; box: HTMLInputElement; card: HTMLElement }[] = []
  const selected = () => candidates.filter(item => item.box.checked).map(item => item.choice)
  const together = button("", undefined, "tavern-script-group-review")
  together.onclick = () => review({ choices: selected(), resume: false })

  function update() {
    const count = selected().length
    together.textContent = tr("一起处理（{0}/4）", count)
    together.disabled = count < 2
    for (const { box } of candidates) box.disabled = !box.checked && count === 4
  }

  function add(card: HTMLElement, choice: ScriptChoice) {
    const box = el("input", "tavern-script-select")
    box.type = "checkbox"
    box.onchange = update
    candidates.push({ choice, box, card })
  }

  function mount() {
    // Keep the Host's catalogue order even if the user ticked the last box first.
    if (candidates.length > 1) {
      for (const { choice, box, card } of candidates) {
        const label = el("label", "tool-row")
        label.append(box, el("span", "", tr("一起处理 · {0}", choice.title)))
        card.append(label)
      }
      update()
      list.append(row(together))
    }
    if (!continuation?.length) return
    const choices = candidates.map(c => c.choice).filter(c => continuation.includes(c.script.digest))
    if (choices.length !== continuation.length || choices.some((c, i) => c.script.digest !== continuation[i])) return
    const resume = button(tr("沿用上次监听"), undefined, "tavern-script-group-resume")
    resume.onclick = () => review({ choices, resume: true })
    list.prepend(row(resume))
  }

  return { add, mount }
}

export function scriptSource(script: Script) {
  const text = maskSecrets(script.content)
  const section = document.createDocumentFragment()
  section.append(el("strong", "", tr("源码预览")))
  if (text !== script.content)
    section.append(el("p", "problem", tr("预览已遮挡疑似敏感信息。确认后将运行原始脚本。")))
  section.append(el("pre", "tavern-script-source", text))
  return section
}
