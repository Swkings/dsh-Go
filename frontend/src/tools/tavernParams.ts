import type { GenerationParams } from "../../bindings/github.com/Swkings/dsh-Go/internal/tavern/models"
import { tr } from "../i18n"
import { button, el } from "../ui"
import { field } from "./common"
import "./tavernParams.css"

export function generationFields(effective: GenerationParams, previous?: GenerationParams | null) {
  const panel = el("details", "tavern-params")
  const grid = el("div", "tavern-param-grid")
  grid.append(el("span"), el("small", "", tr("上次保存的生效值")), el("small", "", tr("本对话覆盖值")))
  const warning = el("p", "problem")
  warning.setAttribute("role", "alert")

  function setting(key: keyof GenerationParams, label: string, length = false) {
    const output = el("output", "", String(effective?.[key] ?? tr("未设置")))
    output.dataset.effective = key
    output.setAttribute("aria-label", label + " · " + tr("上次保存的生效值"))
    // Invalid number inputs can become empty strings, which would remove an override.
    const original = String(previous?.[key] ?? "")
    const input = field(label, "text", original)
    input.name = key
    input.placeholder = tr("跟随")
    if (length) input.inputMode = "numeric"
    input.oninput = () => {
      if (input.hasAttribute("aria-invalid")) {
        input.removeAttribute("aria-invalid")
        warning.textContent = ""
      }
    }
    grid.append(el("span", "", label), output, input)
    return { key, input, length, label, original }
  }

  const fields = [
    setting("temperature", tr("温度")),
    setting("top_p", "Top P"),
    setting("presence_penalty", tr("存在惩罚")),
    setting("frequency_penalty", tr("频率惩罚")),
    setting("openai_max_context", tr("上下文上限"), true),
    setting("openai_max_tokens", tr("输出上限"), true),
  ]

  function clearError() {
    warning.textContent = ""
    for (const { input } of fields) input.removeAttribute("aria-invalid")
  }
  const reset = button(tr("清空参数覆盖"), undefined, "tavern-params-reset")
  reset.onclick = () => {
    clearError()
    for (const { input } of fields) input.value = ""
  }
  panel.append(
    el("summary", "", tr("生成参数")),
    el("p", "", tr("留空沿用预设或默认值。采样参数填 0 会保留。长度单位为 Token。")),
    grid,
    warning,
    el("p", "", tr("从 DeepSeek 导入的对话，上下文上限至少为 65536，输出上限至少为 2000。")),
    reset,
  )

  function read() {
    clearError()
    // Leave legacy values intact when only editing the preset or persona.
    if (fields.every(({ input, original }) => input.value.trim() === original)) return {}
    const overrides: GenerationParams = {}
    for (const { key, input, length, label } of fields) {
      const raw = input.value.trim()
      if (!raw) continue
      const value = Number(raw)
      if (!Number.isFinite(value) || (length && (!Number.isInteger(value) || value <= 0))) {
        panel.open = true
        warning.textContent = length ? tr("「{0}」须为正整数。", label) : tr("请为「{0}」输入有限数值。", label)
        input.setAttribute("aria-invalid", "true")
        input.focus()
        return null
      }
      overrides[key] = value
    }
    return { overrides }
  }
  return { panel, read }
}
