// @vitest-environment jsdom
import { afterEach, expect, it } from "vitest"
import inputs from "../../sdk/plugin-kit/test/parity/style-inputs.json?raw"
import { pluginView } from "./dshUIPlugin"
import { applyLanguage, languages, tr } from "./i18n"

afterEach(async () => {
  await applyLanguage("zh")
})

function draw(name: string) {
  const sample = JSON.parse(inputs).find((s: { name: string }) => s.name === name)
  return pluginView(sample.view, sample.budget)!
}

const body = (root: Element) => root.querySelector<HTMLElement>(".dsh-ui-rich")!
function pair(light: string, dark: string) {
  const probe = document.createElement("span")
  probe.style.color = "light-dark(#" + light + ", #" + dark + ")"
  return probe.style.color
}

// The following values are the SDK's readStyle output for these fixtures.
it("uses the SDK theme and span backgrounds for contrast and honors maxLines", () => {
  const [line, highlights] = draw("both theme corrections").querySelectorAll<HTMLElement>(".dsh-ui-rich")
  expect(line.style.webkitLineClamp).toBe("2")
  expect(line.style.color).toBe(pair("6f6f6f", "ffffff"))
  const span = highlights.querySelector("span")!
  expect(span.style.color).toBe(pair("23794d", "6ba989"))
  expect(span.style.backgroundColor).toBe(pair("f2e9f2", "3e3040"))
  expect(span.style.fontFamily).toBe("monospace")
  const [inside, outside] = draw("sibling background restoration").querySelectorAll<HTMLElement>(".dsh-ui-rich")
  expect(inside.style.color).toBe(pair("646464", "8a8a8a"))
  expect(outside.style.color).toBe(pair("737373", "919191"))
  expect(body(draw("accent app follows the palette; app is no colour")).style.color).toBe(pair("4b67b4", "899bce"))
})

it("uses inert inline formatting for plain fallback text and preserves the original style gallery layout", () => {
  const content = "**Focus** `focus.week` ![icon](asset:badge) [guide](javascript:never)"
  const fallback = { type: "text", text: content }
  const metric = { type: "metric", label: "完成率", value: "70%", style: { size: "title", align: "end" } }
  const row = {
    type: "row",
    style: { columns: [1, 1], gap: "M" },
    children: [
      { type: "stack", style: { card: "tinted", padding: "M", background: "teal" }, children: [fallback] },
      { type: "stack", style: { card: "outlined", padding: "M" }, children: [metric] },
    ],
  }
  const view = pluginView(
    {
      v: 2,
      type: "stack",
      style: { gap: "L" },
      children: [row, { type: "callout", text: "Notice", tone: "warn" }],
    },
    "panel",
  )!
  expect(body(view).textContent).toBe("Focus focus.week icon guide")
  expect(body(view).querySelector("strong")?.textContent).toBe("Focus")
  expect(view.querySelector(".dsh-plugin-code")?.textContent).toBe("focus.week")
  expect(view.querySelector("a,button,img,script")).toBeNull()
  expect(view.outerHTML).not.toMatch(/asset:badge|javascript:/)
  expect(view.querySelector<HTMLElement>(".dsh-ui-row")?.style.gap).toBe("12px")
  expect(view.querySelector<HTMLElement>(".outlined .dsh-ui-metric")?.style.textAlign).toBe("end")
  expect([...view.querySelectorAll<HTMLElement>(".dsh-ui-rich")].at(-1)?.style.color).toContain("light-dark")
})

it("drops malformed spans without CSS, navigation, or action interpretation and preserves v1 fallback", () => {
  const view = draw("unknown styles and forbidden geometry")
  expect(body(view).textContent).toBe("plain")
  expect(view.outerHTML).not.toMatch(/https:|position:|gradient|opacity|line-clamp|80px|italic/)
  expect(view.querySelector("a,button,img,iframe")).toBeNull()
  for (const name of ["v1 ignores styles", "unknown version falls back"]) {
    const text = body(draw(name))
    expect(text.textContent).toBe("fallback")
    expect(text.style.color).toBe("")
  }
  const raw = { v: 2, type: "text", text: "fallback", spans: [null, { color: "green" }] }
  expect(body(pluginView(raw, "panel")!).textContent).toBe("fallback")
  expect(pluginView({ ...raw, text: undefined, spans: [{ text: "rich" }] }, "panel")).toBeUndefined()
})

it("uses the SDK rich span counts after projection and retains plain text at exhaustion", async () => {
  const spans = Array.from({ length: 33 }, () => ({ text: "x" }))
  const text = { type: "text", text: "fallback", spans }
  for (const [profile, limit] of [
    ["panel", 256],
    ["toolCard", 64],
  ] as const) {
    const view = pluginView({ v: 2, type: "stack", children: Array(limit / 32 + 1).fill(text) }, profile)!
    expect(view.querySelectorAll(".dsh-ui-rich span")).toHaveLength(limit)
    expect(body(view).textContent).toBe("x".repeat(32))
    expect(view.textContent).toContain("fallback")
  }
  const long = { v: 2, ...text, spans: [{ text: "x".repeat(5000) }, { text: "unreachable" }] }
  expect(body(pluginView(long, "panel")!).textContent).toBe("x".repeat(2000) + "…")
  for (const locale of Object.keys(languages)) {
    await applyLanguage(locale)
    expect(
      pluginView({ ...text, v: 2, richTruncated: true, spans: spans.slice(0, 32) }, "toolCard")?.textContent,
    ).toContain(tr("富文本超出上限，已截断"))
  }
})

it("limits text, metric values and callouts only for valid line counts in the v2 profile", () => {
  for (const maxLines of [1, 20, 21, 0, 2.5, "2", "1;display:none"]) {
    const style = { maxLines, align: "end" }
    const children = [
      { type: "metric", label: "a", value: 123, style },
      { type: "callout", text: "t", style },
    ]
    const view = pluginView({ type: "stack", v: 2, children }, "panel")!
    const parts = view.querySelectorAll<HTMLElement>(".dsh-ui-rich,.dsh-ui-metric strong")
    expect(parts).toHaveLength(2)
    for (const part of parts) {
      expect(part.style.webkitLineClamp).toBe(maxLines === 1 || maxLines === 20 ? String(maxLines) : "")
      expect(part.style.textAlign).toBe("end")
    }
  }
})
