import { tr } from "../i18n"
import { button, el } from "../ui"
import { maskSecrets } from "../privacy"
import { row } from "./common"
import { type Detail, raster, type Title } from "./workshopModel"

type Colors = Record<string, string>
type RGB = number[]
interface Theme {
  palette?: { seed?: string; seedDark?: string; light?: Colors; dark?: Colors }
  typography?: { readingFont?: string; headingFont?: string; readingLineHeight?: number }
  shapes?: { cornerScale?: number; bubbleRadius?: number; composerRadius?: number; cardRadius?: number }
  surfaces?: { backdropImage?: string; pattern?: string }
  components?: { assistantStyle?: string; composerHint?: Title; sendButtonShape?: string }
  emptyState?: { heroImage?: string; greeting?: Title; heroGlyph?: string }
}

const white = [255, 255, 255]
const black = [0, 0, 0]
const mix = (from: RGB, to: RGB, f: number) => from.map((n, i) => Math.round(n + (to[i] - n) * f))
const css = (rgb: RGB) => "#" + rgb.map(c => c.toString(16).padStart(2, "0")).join("")

function color(value: string | undefined, fallback: RGB): RGB {
  if (!value || !/^#[0-9a-f]{6}([0-9a-f]{2})?$/i.test(value)) return fallback
  // Pack colors use Flutter's #AARRGGBB, not the CSS alpha order.
  const rgb = value
    .slice(-6)
    .match(/../g)!
    .map(pair => parseInt(pair, 16))
  return value.length === 9 ? mix(fallback, rgb, parseInt(value.slice(1, 3), 16) / 255) : rgb
}

function luminance(rgb: RGB) {
  const [r, g, b] = rgb.map(c => (c / 255 <= 0.04045 ? c / 255 / 12.92 : ((c / 255 + 0.055) / 1.055) ** 2.4))
  return r * 0.2126 + g * 0.7152 + b * 0.0722
}

// The shell reuses one text color across the page, sidebar and selected rows.
function legible(fg: RGB, surfaces: RGB[], dark: boolean, min = 4.5) {
  const pole = dark ? white : black
  const backgrounds = surfaces.map(luminance)
  for (let i = 0; i <= 64; i++) {
    const next = mix(fg, pole, i / 64)
    const light = luminance(next)
    if (backgrounds.every(bg => (Math.max(light, bg) + 0.05) / (Math.min(light, bg) + 0.05) >= min)) return next
  }
  return pole
}

function font(value?: string) {
  if (value === "serif") return 'Georgia, "Songti SC", "Noto Serif CJK SC", serif'
  if (value === "mono" || value === "monospace") return 'ui-monospace, "Cascadia Code", monospace'
  return "inherit"
}

function variables(detail: Detail, dark: boolean) {
  const { palette: p, typography, shapes: s, components, surfaces, emptyState } = detail.manifest as Theme
  const t = (dark ? p?.dark : p?.light) || {}
  const seed = color(t.primary || (dark ? p?.seedDark : undefined) || p?.seed, [66, 96, 205])
  const surface = (requested: string | undefined, fallback: RGB) => {
    const candidate = color(requested, fallback)
    return (dark ? luminance(candidate) <= 0.15 : luminance(candidate) >= 0.5) ? candidate : fallback
  }
  const bg = surface(t.surface || t.backdropTop, mix(dark ? [17, 19, 24] : white, seed, dark ? 0.06 : 0.02))
  const toned = (amount: number) => surface(css(mix(bg, dark ? white : black, amount)), bg)
  const panel = surface(t.backdropBottom, toned(0.035))
  const soft = surface(t.primaryContainer, toned(0.08))
  const bubble = surface(t.userBubble, soft)
  const composer = surface(t.composerFill, bg)
  const code = surface(t.codeWellBg, panel)
  const all = [bg, panel, soft, bubble, composer, code]
  const text = (value: string | undefined, fallback: RGB) => css(legible(color(value, fallback), all, dark))
  const ink = color(t.onSurface, dark ? [236, 237, 241] : [31, 39, 55])
  const radius = (px: number) => `${px * (s?.cornerScale ?? 1)}px`
  const image = (name?: string) => {
    const url = name && raster(detail.assets?.[name])
    return url ? `url("${url}")` : "none"
  }
  return {
    bg: css(bg),
    panel: css(panel),
    soft: css(soft),
    ink: text(undefined, ink),
    line: css(legible(color(t.outline || t.outlineVariant, toned(0.23)), [bg, panel], dark, 3)),
    muted: text(t.onSurfaceVariant, mix(ink, bg, 0.37)),
    accent: text(undefined, seed),
    solid: css(legible(color(t.sendButton, seed), [white], false)),
    danger: text(t.danger, [199, 59, 74]),
    good: text(t.success, [30, 139, 93]),
    "ws-bubble": css(bubble),
    "ws-bubble-text": text(t.onUserBubble, ink),
    "ws-code": css(code),
    "ws-code-text": text(t.codeWellFg, ink),
    "ws-composer": css(composer),
    "ws-title": text(t.heading, ink),
    "ws-link": text(t.link, seed),
    "ws-reading": font(typography?.readingFont),
    "ws-heading": font(typography?.headingFont),
    "ws-leading": String(typography?.readingLineHeight ?? 1.78),
    "ws-card": radius(s?.cardRadius ?? 14),
    "ws-round": radius(s?.bubbleRadius ?? 18),
    "ws-input": radius(s?.composerRadius ?? 20),
    "ws-send": components?.sendButtonShape === "square" ? "4px" : "50%",
    "ws-edge": components?.assistantStyle === "leftRule" ? "3px solid var(--accent)" : "none",
    "ws-hero": image(emptyState?.heroImage),
    "ws-backdrop": image(surfaces?.backdropImage),
  }
}

let theme: Detail | undefined
let trial: Detail | undefined
let applied: string[] = []
let observer: MutationObserver | undefined

function paint(host: HTMLElement, detail: Detail, dark: boolean) {
  const vars = variables(detail, dark)
  for (const [name, value] of Object.entries(vars)) host.style.setProperty(`--${name}`, value)
  return Object.keys(vars)
}

function updateTheme() {
  const root = document.documentElement
  const active = trial || theme
  if (active) {
    applied = paint(root, active, root.dataset.theme === "dark")
    root.dataset.workshopTheme = active.entry.id
    root.toggleAttribute("data-workshop-hero", root.style.getPropertyValue("--ws-hero") !== "none")
  } else {
    for (const name of applied) root.style.removeProperty(`--${name}`)
    applied = []
    delete root.dataset.workshopTheme
    root.removeAttribute("data-workshop-hero")
  }
}

// Theme packs never change the user's saved light/dark preference.
export function applyTheme(detail?: Detail) {
  theme = detail
  observer?.disconnect()
  if (detail) {
    observer = new MutationObserver(updateTheme)
    observer.observe(document.documentElement, { attributes: true, attributeFilter: ["data-theme"] })
  }
  updateTheme()
}

export function themeSample(detail: Detail, dark: boolean) {
  const pack = detail.manifest as Theme
  const sample = el("div", "ws-sample")
  paint(sample, detail, dark)
  const header = el("div", "ws-sample-bar")
  header.append(el("i"), el("i"), el("i"))
  const greeting = pack.emptyState?.greeting
  const hint = pack.components?.composerHint
  const localized = (v?: Title) =>
    document.documentElement.lang.startsWith("zh") ? v?.zh || v?.en : v?.en || v?.zh
  sample.append(
    header,
    el("strong", "", maskSecrets(localized(greeting) || tr("新对话"))),
    el("span", "ws-bubble", tr("我们从哪里开始？")),
    el("span", "ws-answer", tr("先聊聊你的想法。")),
    el("span", "ws-input", maskSecrets(localized(hint) || tr("输入消息"))),
  )
  return sample
}

export function themePreview(detail: Detail, dialog: HTMLDialogElement) {
  const root = el("div", "ws-theme")
  const light = button(tr("浅色"))
  const dark = button(tr("深色"))
  const trialButton = button(tr("全窗口试看"))
  const controls = row(light, dark, trialButton)
  const samples = el("div")
  root.append(samples, controls)
  function draw(isDark: boolean) {
    dark.setAttribute("aria-pressed", String(isDark))
    light.setAttribute("aria-pressed", String(!isDark))
    samples.replaceChildren(themeSample(detail, isDark))
  }
  light.onclick = () => draw(false)
  dark.onclick = () => draw(true)
  draw(document.documentElement.dataset.theme === "dark")
  function stop() {
    if (trial !== detail) return
    trial = undefined
    updateTheme()
    dialog.classList.remove("ws-trying")
    trialButton.textContent = tr("全窗口试看")
  }
  trialButton.onclick = () => {
    if (trial === detail) return stop()
    trial = detail
    updateTheme()
    dialog.classList.add("ws-trying")
    trialButton.textContent = tr("结束试看")
  }
  dialog.addEventListener("close", stop, { once: true })
  return root
}
