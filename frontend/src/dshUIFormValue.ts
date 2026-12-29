// SPDX-FileCopyrightText: 2026 Fei2411 and the DS Bot contributors
// SPDX-License-Identifier: Apache-2.0
// Adapted from dsh_ui_live.dart and dsh_ui_plugin_controls_model.dart. See THIRD_PARTY_NOTICES.md.
import { tr } from "./i18n"
import { maskSecrets, withoutAppNotes } from "./privacy"
import { invalid, text, type Data } from "./dshUIFields"
import { dateBound, inputOptions, inputShown, numeric } from "./dshUIInputs"
import { flatLabel, replyText } from "./dshUIReplyText"

const patterns = new Map([
  ["email", /^[^\s@]+@[^\s@.]+(?:\.[^\s@.]+)+$/],
  ["integer", /^[+-]?[0-9]+$/],
  ["decimal", /^[+-]?(?:[0-9]+(?:\.[0-9]+)?|\.[0-9]+)$/],
  ["alphanumeric", /^[A-Za-z0-9]+$/],
  ["slug", /^[a-z0-9]+(?:-[a-z0-9]+)*$/],
])

function validDate(value: unknown, node: Data) {
  try {
    const day = dateBound(value)
    return day >= dateBound(node.minDate ?? "1900-01-01") && day <= dateBound(node.maxDate ?? "2100-12-31")
  } catch (error) {
    if (error !== invalid) throw error
    return false
  }
}

function initial(node: Data) {
  switch (node.type) {
    case "toggle":
      return false
    case "slider": {
      const { min, max } = numeric(node)
      return node.range === true ? [min, max] : min
    }
    case "stepper": {
      const { min, max } = numeric(node)
      return Math.max(min, Math.min(max, 0))
    }
    case "rating":
      return 0
    case "chips":
      if (node.multi === true) return []
  }
  return ""
}

// Raw values are used only for local checks and the original 4096-byte
// validation budget. Only the words visible to the user enter the reply.
type Answer = { shown: string; value: unknown } | { error: string }
function answer(node: Data, field: HTMLElement): Answer {
  const value = node.value ?? initial(node)
  const bad = { error: tr("请检查此项的格式。") }
  const empty = typeof value === "string" ? !value.trim() : Array.isArray(value) && !value.length
  if (empty)
    return node.required === true
      ? { error: tr("请填写必填项。") }
      : { shown: "—", value: node.type === "number" ? null : value }
  if (typeof value === "string") {
    const length = [...value].length
    const max = typeof node.maxLength === "number" ? Math.trunc(Math.max(1, Math.min(2000, node.maxLength))) : 256
    const min = typeof node.minLength === "number" ? Math.trunc(Math.max(0, Math.min(max, node.minLength))) : 0
    if (length < min || length > max) return { error: tr("请输入 {0} 到 {1} 个字符。", min, max) }
    if (typeof node.pattern === "string" && !patterns.get(node.pattern)?.test(value)) return bad
  }
  switch (node.type) {
    case "slider":
    case "stepper":
    case "number":
    case "rating": {
      const rating = node.type === "rating"
      const { min, max } = rating ? { min: 0, max: inputOptions(node).length } : numeric(node)
      const pair = node.type === "slider" && node.range === true
      const raw = pair && Array.isArray(value) ? value : [value]
      if (raw.length !== (pair ? 2 : 1)) return bad
      const numbers = raw.map(v =>
        typeof v === "number" ||
        (typeof v === "string" && /^[+-]?(?:\d+(?:\.\d*)?|\.\d+)(?:[Ee][+-]?\d+)?$/.test(v.trim()))
          ? Number(v)
          : NaN,
      )
      if (
        !numbers.every(Number.isFinite) ||
        (rating && !Number.isInteger(numbers[0])) ||
        (pair && numbers[0] > numbers[1])
      )
        return bad
      if (numbers.some(n => n < min || n > max)) return { error: tr("请输入 {0} 到 {1} 之间的数值。", min, max) }
      if (rating) return { shown: numbers[0] + "/" + max, value: numbers[0] }
      if (node.type === "number") {
        const shown = field.querySelector("input")!.value
        if (!shown || Number(shown) !== numbers[0]) return bad
        // Dart distinguishes numeric defaults from digits typed by the user.
        return { shown: typeof value === "number" ? inputShown(node, text(value)) : shown, value: numbers[0] }
      }
      return { shown: field.querySelector("output")!.value, value: pair ? numbers : numbers[0] }
    }
    case "toggle":
      return typeof value === "boolean" ? { shown: value ? tr("是") : tr("否"), value } : bad
    case "chips":
    case "segmented":
    case "select": {
      const multi = node.type === "chips" && node.multi === true
      if (multi !== Array.isArray(value)) return bad
      const options = inputOptions(node)
      const labels: string[] = []
      for (const chosen of Array.isArray(value) ? value : [value]) {
        const option = options.find(o => o.value === chosen)
        if (!option) return { error: tr("请重新选择有效选项。") }
        labels.push(option.label)
      }
      return { shown: labels.join("、"), value }
    }
    case "date":
      if (!validDate(value, node)) return { error: tr("请选择有效范围内的日期。") }
      break
    case "time":
      if (typeof value !== "string" || !/^(?:[01]\d|2[0-3]):[0-5]\d$/.test(value)) return bad
      break
  }
  if (typeof value !== "string") return bad
  if (maskSecrets(value) !== value) return { error: tr("请移除回复中的敏感信息。") }
  if (field.querySelector<HTMLInputElement>("input,textarea")!.value !== value.replace(/\r\n?/g, "\n")) return bad
  return { shown: value, value }
}

export function formMessage(title: string, inputs: Data[], fields: HTMLFieldSetElement[]) {
  const parts: string[] = []
  const values: Data = {}
  const errors = new Map<HTMLFieldSetElement, string>()
  inputs.forEach((node, i) => {
    if (node.readOnly === true) return
    const field = fields[i]
    const result = answer(node, field)
    if ("error" in result) {
      errors.set(field, result.error)
      return
    }
    values["data." + node.bind] = result.value
    parts.push(flatLabel(text(node.label)) + "=" + (flatLabel(result.shown) || "—"))
  })
  if (errors.size) return { errors }
  if (new TextEncoder().encode(JSON.stringify({ values })).length > 4096)
    return { error: tr("表单内容过长，请缩短后重试。") }
  const message = replyText({ kind: "form", title, value: parts.join("；"), other: "" })
  if (maskSecrets(message) !== message || withoutAppNotes(message) !== message)
    return { error: tr("请移除回复中的敏感信息。") }
  return { message }
}
