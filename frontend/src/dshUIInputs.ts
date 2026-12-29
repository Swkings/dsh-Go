// SPDX-FileCopyrightText: 2026 Fei2411 and the DS Bot contributors
// SPDX-License-Identifier: Apache-2.0
// Adapted from dsh_ui_live_controls.dart and dsh_ui_plugin_controls_model.dart.
// See THIRD_PARTY_NOTICES.md.
import { tr } from "./i18n"
import { button, el } from "./ui"
import { invalid, items, object, text, type Data } from "./dshUIFields"
import { record } from "./dshUILive"
import "./dshUIInputs.css"

export type Edit = (field: HTMLElement, key: string, value: unknown) => boolean
type Change = (value: unknown) => boolean

// The resolver rebuilds arrays. Compare choice labels and values by content so
// selecting a button does not discard keyboard focus, even after a second edit.
export function keepInput(old: Data, next: Data, editing: boolean) {
  return (
    typeof next.bind === "string" &&
    Object.keys(next).every(key => {
      const a = old[key],
        b = next[key]
      if (a === b || (key === "value" && editing)) return true
      if (key !== "options" || !Array.isArray(a) || !Array.isArray(b) || a.length !== b.length) return false
      return a.every((v, i) => {
        const w = b[i]
        return v === w || (record(v) && record(w) && v.label === w.label && v.value === w.value)
      })
    })
  )
}

function numericValue(value: unknown) {
  if (typeof value !== "number" && typeof value !== "string") throw invalid
  const n = Number(value)
  if (!Number.isFinite(n)) throw invalid
  return n
}

export function numeric(raw: Data) {
  function number(key: string, fallback: number) {
    const n = raw[key]
    if (n == null) return fallback
    if (typeof n !== "number" || !Number.isFinite(n) || Math.abs(n) > 1e12) throw invalid
    return n
  }
  const signed = raw.type === "number" || raw.type === "stepper"
  const min = number("min", signed ? -1e9 : 0)
  const max = number("max", signed ? 1e9 : 100)
  const step = number("step", 1)
  if (min >= max || step < 1e-9) throw invalid
  return { min, max, step }
}

export function inputShown(raw: Data, value: string) {
  const prefix = text(raw.prefix ?? "", 8),
    unit = text(raw.unit ?? "", 8)
  return prefix + value + (/^[a-zA-Z\u4e00-\u9fff]/.test(unit) ? " " : "") + unit
}

function scale(raw: Data, field: HTMLElement, label: string, edit: Change) {
  const { min, max, step } = numeric(raw)
  const clean = (v: number) => Math.min(max, Math.max(min, Number(v.toPrecision(15))))
  const decimals = new Intl.NumberFormat("en", { maximumFractionDigits: 15 })
  const shown = (v: number[]) => inputShown(raw, v.map(n => decimals.format(n)).join(" – "))
  const output = el("output")
  field.append(output)
  if (raw.type === "stepper") {
    const minus = button("−"),
      plus = button("+")
    minus.setAttribute("aria-label", tr("减小{0}", label))
    plus.setAttribute("aria-label", tr("增大{0}", label))
    field.prepend(minus)
    field.append(plus)
    let value = clean(numericValue(raw.value ?? 0))
    function paint() {
      output.value = shown([value])
      minus.disabled = clean(value - step) === value
      plus.disabled = clean(value + step) === value
    }
    function move(delta: number) {
      const next = clean(value + delta)
      if (edit(next)) value = next
      paint()
    }
    minus.onclick = () => move(-step)
    plus.onclick = () => move(step)
    paint()
    return
  }
  const divisions = (max - min) / step
  if (divisions < 1 || divisions > 1000 || Math.abs(divisions - Math.round(divisions)) > 1e-7) throw invalid
  const pair = raw.range === true
  const values = pair ? (raw.value ?? [min, max]) : [raw.value ?? min]
  if (!Array.isArray(values) || values.length !== (pair ? 2 : 1)) throw invalid
  const current = values.map(v => clean(numericValue(v)))
  if (pair && current[0] > current[1]) throw invalid
  const sliders = current.map((_, i) => {
    const slider = el("input")
    slider.type = "range"
    slider.min = String(min)
    slider.max = String(max)
    slider.step = String(step)
    slider.setAttribute("aria-label", pair ? (i ? tr("{0}上限", label) : tr("{0}下限", label)) : label)
    slider.oninput = () => {
      const next = current.slice()
      next[i] = clean(slider.valueAsNumber)
      if (pair && next[0] > next[1]) next[i] = current[1 - i]
      if (edit(pair ? next : next[0])) current[i] = next[i]
      paint()
    }
    return slider
  })
  function paint() {
    output.value = shown(current)
    sliders.forEach((slider, i) => {
      slider.value = String(current[i])
      slider.setAttribute("aria-valuetext", shown([current[i]]))
    })
  }
  field.append(...sliders)
  paint()
}

export function inputOptions(raw: Data) {
  const seen = new Set<string>()
  const rating = raw.type === "rating"
  const options = rating
    ? Array.from({ length: Math.max(1, Math.min(10, Math.floor(numericValue(raw.max ?? 5)))) }, (_, i) => ({
        label: String(i + 1),
        value: String(i + 1),
      }))
    : items(raw.options, 24).map(entry => {
        const info: Data =
          typeof entry === "number" || typeof entry === "string" ? { label: String(entry) } : object(entry)
        const value = info.value ?? info.label
        if (
          (typeof value !== "string" && typeof value !== "number") ||
          !String(value) ||
          String(value).length > 200 ||
          seen.has(String(value))
        )
          throw invalid
        seen.add(String(value))
        if (typeof info.label !== "string" || !info.label) throw invalid
        return { label: text(info.label, 80), value: String(value) }
      })
  if (!options.length) throw invalid
  return options
}

function choices(raw: Data, field: HTMLElement, label: string, edit: Change) {
  const rating = raw.type === "rating"
  const options = inputOptions(raw)
  const multi = raw.type === "chips" && raw.multi === true
  const initial = multi && Array.isArray(raw.value) ? raw.value : [raw.value ?? ""]
  if (initial.length > 24 || initial.some(v => typeof v !== "number" && typeof v !== "string")) throw invalid
  let selected = initial.map(String)
  if (raw.type === "select") {
    const select = el("select")
    select.setAttribute("aria-label", label)
    const placeholder = new Option(text(raw.placeholder ?? "—"), "")
    placeholder.disabled = true
    select.add(placeholder)
    // The DOM only needs local indexes, never opaque option payloads.
    options.forEach(({ label }, i) => select.add(new Option(label, String(i))))
    select.selectedIndex = options.findIndex(o => o.value === selected[0]) + 1
    select.onchange = () => {
      const option = options[select.selectedIndex - 1]
      if (option && edit(option.value)) selected = [option.value]
      select.selectedIndex = options.findIndex(o => o.value === selected[0]) + 1
    }
    field.append(select)
    return
  }
  const buttons = options.map(({ label, value }) => {
    const choice = button(label)
    choice.onclick = () => {
      const next = multi
        ? selected.includes(value)
          ? selected.filter(v => v !== value)
          : [...selected, value]
        : [value]
      if (edit(multi ? next : rating ? Number(value) : value)) selected = next
      paint()
    }
    return choice
  })
  function paint() {
    buttons.forEach((b, i) => b.setAttribute("aria-pressed", String(selected.includes(options[i].value))))
  }
  field.append(...buttons)
  paint()
}

export function dateBound(value: unknown) {
  if (typeof value !== "string" || !/^(19\d\d|20\d\d|2100)-\d\d-\d\d$/.test(value)) throw invalid
  const stamp = Date.parse(value + "T00:00Z")
  if (!Number.isFinite(stamp) || new Date(stamp).toISOString().slice(0, 10) !== value) throw invalid
  return value
}

function entry(raw: Data, field: HTMLElement, label: string, edit: Change) {
  const lines = Math.max(1, Math.min(8, numericValue(raw.maxLines ?? (raw.multiline ? 4 : 1))))
  const control = raw.type === "textField" && lines > 1 ? el("textarea") : el("input")
  if (control instanceof HTMLTextAreaElement) control.rows = lines
  else if (raw.type === "number") {
    const spec = numeric(raw)
    control.type = "number"
    control.min = String(spec.min)
    control.max = String(spec.max)
    control.step = String(spec.step)
  } else if (raw.type === "date") {
    control.type = "date"
    control.min = dateBound(raw.minDate ?? "1900-01-01")
    control.max = dateBound(raw.maxDate ?? "2100-12-31")
    if (control.max < control.min) throw invalid
  } else if (raw.type === "time") control.type = "time"
  const size =
    raw.type === "textField" && typeof raw.maxLength === "number"
      ? Math.min(2000, Math.max(1, raw.maxLength))
      : 256
  control.setAttribute("aria-label", label)
  control.autocomplete = "off"
  control.spellcheck = false
  control.placeholder = text(raw.placeholder ?? "")
  let prior = typeof raw.value === "number" ? String(raw.value) : text(raw.value ?? "", 4000)
  control.value = prior
  control.oninput = () => {
    const next = [...control.value].slice(0, size).join("")
    if (edit(next)) prior = next
    if (control.value !== prior) control.value = prior
  }
  if (raw.type === "number") {
    const prefix = text(raw.prefix ?? "", 8)
    const unit = text(raw.unit ?? "", 8)
    if (prefix) field.append(el("span", "", prefix))
    control.style.flex = "1"
    field.append(control)
    if (unit) field.append(el("span", "", unit))
  } else field.append(control)
}

export function localInput(raw: Data, key: string, change: Edit) {
  if (
    raw.password === true ||
    raw.obscureText === true ||
    raw.inputType === "password" ||
    raw.keyboardType === "password"
  )
    throw invalid
  if (typeof raw.label !== "string" || !raw.label.trim()) throw invalid
  if (
    raw.pattern != null &&
    (typeof raw.pattern !== "string" ||
      !["email", "integer", "decimal", "alphanumeric", "slug"].includes(raw.pattern))
  )
    throw invalid
  const label = text(raw.label)
  const box = el("fieldset", "dsh-ui-input")
  box.dataset.kind = String(raw.type)
  box.disabled = raw.readOnly === true
  const field = el("div")
  box.append(el("legend", "", label + (raw.required === true ? " *" : "")), field)
  const edit: Change = value =>
    !box.disabled && box.isConnected && !box.closest("[hidden],[inert]") && change(box, key, value)
  switch (raw.type) {
    case "stepper":
    case "slider":
      scale(raw, field, label, edit)
      break
    case "toggle": {
      const input = el("input")
      input.type = "checkbox"
      input.setAttribute("role", "switch")
      input.setAttribute("aria-label", label)
      input.checked = raw.value === true
      input.onchange = () => {
        if (!edit(input.checked)) input.checked = !input.checked
      }
      field.append(input)
      break
    }
    case "chips":
    case "select":
    case "rating":
    case "segmented":
      choices(raw, field, label, edit)
      break
    default:
      entry(raw, field, label, edit)
  }
  return box
}
