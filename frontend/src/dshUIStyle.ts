// SPDX-FileCopyrightText: 2026 Fei2411 and the DS Bot contributors
// SPDX-License-Identifier: Apache-2.0
// Adapted from dsh_ui_plugin_styles_model.dart. See THIRD_PARTY_NOTICES.md.
import { record } from "./dshUILive"
import { items, object, text } from "./dshUIFields"
import { el } from "./ui"

const palette: Record<string, number> = {
  red: 0xd04545,
  orange: 0xca6328,
  amber: 0xaa7900,
  green: 0x258051,
  teal: 0x167f84,
  blue: 0x3d6fd6,
  indigo: 0x5b5cc7,
  violet: 0x8554bb,
  pink: 0xb94f83,
  gray: 0x697382,
}

export function color(value: unknown, accent?: unknown): number | undefined {
  if (typeof value !== "string") return
  if (/^#[0-9a-fA-F]{6}$/.test(value)) return Number.parseInt(value.slice(1), 16)
  if (Object.hasOwn(palette, value)) return palette[value]
  if (value === "accent") return accent === "accent" ? palette.blue : (color(accent) ?? palette.blue)
}

function mix(from: number, to: number, fraction: number) {
  const channel = (shift: number) =>
    Math.round(((from >> shift) & 255) * (1 - fraction) + ((to >> shift) & 255) * fraction)
  return (channel(16) << 16) | (channel(8) << 8) | channel(0)
}

function luminance(rgb: number) {
  const channel = (shift: number) => {
    const c = ((rgb >> shift) & 255) / 255
    return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4
  }
  return 0.2126 * channel(16) + 0.7152 * channel(8) + 0.0722 * channel(0)
}

// Native views track the actual backdrop. Model cards retain the bound for
// the strongest allowed tint even when nested.
function readable(request: number, dark: boolean, background?: number) {
  const base = luminance(background ?? (dark ? mix(0x272a33, 0xffffff, 0.16) : mix(0xf8fafe, 0, 0.1))) + 0.05
  function passes(rgb: number) {
    const foreground = luminance(rgb) + 0.05
    return (dark ? foreground / base : base / foreground) >= 4.5
  }
  if (passes(request)) return request
  const target = dark ? 0xffffff : 0
  let lo = 0,
    hi = 1
  for (let i = 0; i < 16; i++) {
    const mid = (lo + hi) / 2
    if (passes(mix(request, target, mid))) hi = mid
    else lo = mid
  }
  return mix(request, target, hi)
}

export type Shades = readonly [number, number]
export const surface: Shades = [0xf8fafe, 0x272a33]

export function pair(light: number, dark: number) {
  const hex = (n: number) => "#" + n.toString(16).padStart(6, "0")
  return "light-dark(" + hex(light) + ", " + hex(dark) + ")"
}
export function tint(rgb: number): Shades {
  return [mix(surface[0], rgb, 0.1), mix(surface[1], rgb, 0.16)]
}

export function layoutFill(style: unknown, accent?: unknown): Shades | undefined {
  if (!record(style)) return
  const rgb = color(style.background, accent) ?? (style.card === "tinted" ? color("accent", accent) : undefined)
  if (rgb != null) return tint(rgb)
  if (style.card === "surface") return [0xf0f3f9, 0x30343f]
}

function choice(value: unknown, options: Record<string, number>) {
  if (typeof value === "string" && Object.hasOwn(options, value)) return options[value]
}

export const spacing = (size: unknown) => choice(size, { S: 8, M: 12, L: 16 })

export function styleLayout(layout: HTMLElement, style: unknown, accent?: unknown) {
  if (!record(style)) return layout
  const background = layoutFill(style, accent)
  const outlined = style.card === "outlined"
  if (background || outlined) {
    layout.classList.add("dsh-ui-panel")
    if (outlined) layout.classList.add("outlined")
    if (background) layout.style.backgroundColor = pair(...background)
  }
  const padding = spacing(style.padding),
    gap = spacing(style.gap)
  if (padding) layout.style.padding = padding + "px"
  if (gap) layout.style.gap = gap + "px"
  if (style.dividers === true) layout.classList.add("dsh-ui-dividers")
  const widths = style.columns
  if (
    layout.classList.contains("dsh-ui-row") &&
    Array.isArray(widths) &&
    widths.length <= 8 &&
    widths.length === layout.childElementCount &&
    widths.every(n => Number.isInteger(n) && n >= 1 && n <= 12)
  ) {
    Array.from(layout.children).forEach((child, i) => {
      ;(child as HTMLElement).style.flexGrow = String(widths[i])
    })
  }
  return layout
}

export function styleText(view: HTMLElement, style: unknown, accent?: unknown, background?: Shades) {
  if (!record(style)) return view
  const rgb = color(style.color, accent)
  if (rgb != null)
    view.style.color = pair(readable(rgb, false, background?.[0]), readable(rgb, true, background?.[1]))
  const count = style.maxLines
  if (background && typeof count === "number" && Number.isInteger(count) && count >= 1 && count <= 20) {
    view.classList.add("dsh-plugin-clamp")
    view.style.webkitLineClamp = String(count)
  }
  const size = choice(style.size, { display: 28, title: 24, subtitle: 20, body: 16, caption: 13, mono: 14 })
  const weight = choice(style.weight, { regular: 400, medium: 500, semibold: 600, bold: 700 })
  if (size) view.style.fontSize = size + "px"
  if (weight) view.style.fontWeight = String(weight)
  if (style.size === "mono" || style.mono === true) view.style.fontFamily = "monospace"
  if (style.align === "start" || style.align === "center" || style.align === "end")
    view.style.textAlign = style.align
  if (style.italic === true) view.style.fontStyle = "italic"
  const lines = [style.underline === true ? "underline" : "", style.strike === true ? "line-through" : ""].filter(
    Boolean,
  )
  if (lines.length) view.style.textDecorationLine = lines.join(" ")
  return view
}

export function richText(raw: unknown, accent: unknown) {
  const body = el("div", "dsh-ui-rich")
  let remaining = 2000
  for (const item of items(raw, 16)) {
    const spec = object(item)
    const value = text(spec.text, remaining)
    remaining -= value.length
    const span = styleText(el("span", "", value), spec, accent)
    const background = color(spec.background, accent)
    if (background != null) span.style.backgroundColor = pair(...tint(background))
    body.append(span)
  }
  return body
}
