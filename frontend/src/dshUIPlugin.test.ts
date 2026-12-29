// @vitest-environment jsdom
import { afterEach, expect, it, vi } from "vitest"
import { assistantMarkdown } from "./dshUI"
import { pluginView } from "./dshUIPlugin"
import { applyLanguage, languages, tr } from "./i18n"

const pixel =
  "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="
const text = { type: "text", text: "safe" }
const stack = (...children: unknown[]) => ({ v: 2, type: "stack", children })
afterEach(async () => {
  vi.unstubAllGlobals()
  vi.clearAllMocks()
  document.body.replaceChildren()
  await applyLanguage("zh")
})

it("renders projected v2 values and localized missing-value diagnostics without interpreting formulas", async () => {
  const metric = { type: "metric", label: "Result", value: "—" }
  for (const locale of Object.keys(languages)) {
    await applyLanguage(locale)
    for (const profile of ["panel", "toolCard"] as const) {
      const raw = stack(metric, { ...metric, value: 8 }, { type: "progress", value: null })
      const view = pluginView({ ...raw, invalidFormula: true }, profile)!
      expect(Array.from(view.querySelectorAll(".dsh-ui-metric strong"), n => n.textContent)).toEqual(["—", "8"])
      expect(view.querySelector(".dsh-ui-progress")?.textContent).toBe("—")
      expect(view.querySelector(".dsh-ui-incomplete")?.textContent).toBe(tr("公式无效或超出上限"))
      expect(pluginView(raw, profile)?.querySelector(".dsh-ui-incomplete")).toBeNull()
      expect(
        pluginView({ ...metric, invalidFormula: true }, profile)?.querySelector(".dsh-ui-incomplete"),
      ).toBeNull()
      expect(pluginView({ ...metric, v: 2, value: { "=": "2+3" } }, profile)).toBeUndefined()
    }
  }
})

it("uses local bitmaps only, leaves asset and network references inert, and localizes failed pictures", async () => {
  const fetch = vi.fn()
  vi.stubGlobal("fetch", fetch)
  const items = [
    { src: pixel, caption: "local", alt: "photo", action: { id: "run" } },
    { src: "https://example.invalid/a", alt: "offline" },
    { src: "asset:icons/foo.png", caption: "caption" },
    { src: "data:image/svg+xml;base64," + btoa("<svg/>") },
    { src: "data:image/png;base64," + btoa("<svg/>") },
    { src: "data:image/png;base64," + btoa("\x89PNG\r\n\x1a\n\0\0\0\rIHDR\0\0\x10\0\0\0\x10\0") },
  ]
  const view = pluginView(
    stack(
      { type: "avatar", src: pixel, alt: "portrait" },
      { type: "gallery", items, columns: 2, aspect: 1.5 },
      {
        type: "emptyState",
        title: "Welcome",
        message: "Nothing yet",
        icon: "star",
        action: { label: "hidden", action: "run" },
      },
      { type: "text", text: "<script>alert(0)</script> [link](javascript:void(0))" },
      { type: "image", src: "file:///local" },
    ),
    "toolCard",
  )!
  expect([...view.querySelectorAll("img")].map(p => p.src)).toEqual([pixel, pixel])
  expect(view.querySelector(".dsh-plugin-avatar img")?.getAttribute("alt")).toBe("portrait")
  expect(view.querySelectorAll(".dsh-plugin-gallery figure")).toHaveLength(6)
  expect(view.querySelector(".dsh-plugin-gallery")?.textContent).toContain("offline")
  expect(view.querySelector(".dsh-ui-empty-state strong")?.textContent).toBe("Welcome")
  expect(view.querySelector("button,script,a,iframe,form,input,video")).toBeNull()
  expect(view.outerHTML).not.toMatch(/example\.invalid|asset:|file:|>hidden</)
  view.querySelector(".dsh-plugin-gallery img")!.dispatchEvent(new Event("error"))
  expect(view.querySelector(".dsh-plugin-gallery figure")?.textContent).toContain("photolocal")
  for (const language of Object.keys(languages)) {
    await applyLanguage(language)
    expect(pluginView({ type: "image" }, "panel")?.textContent).toBe(tr("图片无法显示"))
  }
  expect(fetch).not.toHaveBeenCalled()
})

it("keeps plugin profiles separate from chat controls and enforces tool-card and panel budgets", () => {
  for (const type of ["avatar", "emptyState", "gallery", "image"]) {
    const raw = { type, v: 2, src: pixel, title: "placeholder", items: [{ src: pixel }] }
    expect(
      assistantMarkdown("~~~dsh-ui\n" + JSON.stringify(raw) + "\n~~~").querySelector(".dsh-plugin-view,img"),
    ).toBeNull()
    if (type !== "image") expect(pluginView({ ...raw, v: 1 }, "toolCard")).toBeUndefined()
  }
  for (const type of [
    "actions",
    "options",
    "confirm",
    "form",
    "slider",
    "timer",
    "quiz",
    "plot",
    "checklist",
    "script",
  ]) {
    expect(pluginView({ type, v: 2, children: [text], items: [] }, "panel")).toBeUndefined()
  }
  const gallery = (n: number) => ({ type: "gallery", v: 2, items: Array(n).fill({ src: pixel }) })
  expect(pluginView(gallery(8), "toolCard")?.querySelectorAll("img")).toHaveLength(8)
  expect(pluginView(gallery(24), "panel")?.querySelectorAll("img")).toHaveLength(24)
  expect(pluginView(gallery(25), "panel")).toBeUndefined()
  const many = stack(...Array(13).fill(text))
  for (const raw of [
    stack(...Array(17).fill(text)),
    stack(many, many, many),
    stack(stack(stack(stack(stack(stack(text)))))),
    gallery(9),
  ]) {
    expect(pluginView(raw, "toolCard")).toBeUndefined()
    expect(pluginView(raw, "panel")).toBeDefined()
  }
})

it("draws the read-only usage layout with labels and ordinary local navigation", () => {
  const raw = stack(
    { type: "metric", label: "Today", value: "1.2k" },
    { type: "chart", kind: "bar", categories: ["Mon", "Tue"], series: [{ name: "tokens", values: [2, 5] }] },
    { type: "keyValue", items: [["Input", "1.2k"]] },
    { type: "list", items: [{ title: "model", icon: "robot", action: "run" }] },
    {
      type: "tabs",
      items: [
        { label: "A", children: [{ type: "table", columns: ["a"], rows: [[1]] }] },
        { label: "B", children: [text] },
      ],
    },
  )
  const view = pluginView(raw, "panel")!
  document.body.append(view)
  expect(view.querySelector(".dsh-ui-metric")?.textContent).toContain("1.2k")
  expect(view.querySelector(".dsh-ui-list button")).toBeNull()
  expect(view.querySelector("figure")?.textContent).toContain("tokens")
  expect(view.querySelector(".dsh-ui-pairs")?.textContent).toContain("Input1.2k")
  expect(view.querySelector(".dsh-ui-table")?.textContent).toContain("a1")
  const tabs = view.querySelectorAll<HTMLButtonElement>('[role="tab"]')
  tabs[1].click()
  expect(tabs[1].getAttribute("aria-selected")).toBe("true")
  expect(view.querySelector(".dsh-ui-reply")).toBeNull()
})
