// @vitest-environment jsdom
import { expect, it } from "vitest"
import { assistantMarkdown } from "./dshUI"
import { applyLanguage, languages, tr } from "./i18n"

function draw(...children: unknown[]) {
  const card = {
    type: "stack",
    v: 2,
    accent: "#aa44ee",
    style: { padding: "M", gap: "S", card: "outlined" },
    children,
  }
  const body = assistantMarkdown("~~~dsh-ui\n" + JSON.stringify(card) + "\n~~~")
  const view = body.querySelector<HTMLElement>(".dsh-ui-card")!
  expect(view).not.toBeNull()
  expect(view.classList.contains("dsh-ui-dialect")).toBe(false)
  view.querySelector(".dsh-ui-source")?.remove()
  return view
}

it("shows native v2 list, keyValue, labels, dividers and inert code without treating them as a dialect", () => {
  const view = draw(
    { type: "list", items: [{ title: "机票", subtitle: "单程", trailing: "¥26", tone: "good" }] },
    { type: "keyValue", items: [["费用", "50"], { name: "状态", value: "正常", tone: "success" }] },
    { type: "keyValue", items: { 项目: "1" } },
    { type: "divider" },
    { type: "badge", text: "特价", tone: "warning" },
    { type: "tag", text: "订阅" },
    { type: "spacer", size: "S" },
    { type: "codeBlock", language: "html", code: "<img src=x onerror=alert(1)>" },
  )
  expect(view.querySelector(".dsh-ui-list li")?.textContent).toBe("机票单程¥26")
  expect(view.querySelector(".dsh-ui-pairs dd[data-tone=good]")?.textContent).toBe("正常")
  expect(view.querySelectorAll("dd")).toHaveLength(3)
  expect(view.querySelector("hr")).not.toBeNull()
  expect(view.querySelector(".dsh-ui-badge[data-tone=warn]")?.textContent).toBe("特价")
  expect(view.querySelector("pre code")?.textContent).toBe("<img src=x onerror=alert(1)>")
  expect(view.querySelector("img")).toBeNull()
})

it("reserves icon slots per list, resolves native aliases and keeps plugin actions inert", () => {
  const untrusted = ["shield", "__proto__", "constructor", "https://example.invalid/foo.svg", "<script>", {}]
  const view = draw(
    {
      type: "list",
      items: [
        { title: "A", icon: "check", action: { name: "send" } },
        { title: "B", icon: "done" },
        { title: "C", icon: "star" },
        { title: "D" },
        { title: "E", icon: "bolt" },
        ...untrusted.map(icon => ({ title: "F", icon })),
      ],
    },
    { type: "list", items: [{ title: "G" }] },
  )
  const slots = Array.from(view.querySelectorAll(".dsh-ui-item-icon"), s => s.innerHTML)
  expect(slots).toHaveLength(5 + untrusted.length)
  expect(slots[0]).toContain('aria-hidden="true"')
  expect(slots[0]).toBe(slots[1])
  expect(slots[2]).not.toBe(slots[0])
  expect(slots[3]).toBe("")
  expect(slots[4]).not.toBe(slots[0])
  expect(slots[4]).toContain('width="20"')
  expect(slots.slice(5)).toEqual(untrusted.map(() => slots[4]))
  expect(view.querySelector("img,a,script,button,iframe,[href],[src]")).toBeNull()
  expect(view.outerHTML).not.toContain("example.invalid")
})

it("preserves valid empty collections without losing siblings, including bound rows", async () => {
  try {
    for (const language of Object.keys(languages)) {
      await applyLanguage(language)
      const view = draw(
        { type: "list", items: [] },
        { type: "keyValue", items: [] },
        { type: "keyValue", items: {} },
        { type: "table", rows: [] },
        { type: "text", text: "End" },
      )
      expect(Array.from(view.querySelectorAll(".dsh-ui-empty"), n => n.textContent)).toEqual(
        Array(4).fill(tr("暂无数据")),
      )
      expect(view.textContent).toContain("End")
      expect(view.querySelector("table,button")).toBeNull()
    }
    const card = { v: 2, type: "table", data: { history: [] }, rows: { $: "data.history" } }
    const body = assistantMarkdown("~~~dsh-ui\n" + JSON.stringify(card) + "\n~~~")
    expect(body.querySelector(".dsh-ui-empty")?.textContent).toBe(tr("暂无数据"))
    expect(body.querySelector(".dsh-ui-source")).not.toBeNull()
  } finally {
    await applyLanguage("zh")
  }
})

it("infers numeric columns from currency and unit strings without changing the original values", () => {
  const columns = [
    "Money",
    "Units",
    "Rate",
    "Missing",
    "Mixed",
    { label: "Code", align: "start" },
    { label: "Tag", align: "end" },
    { label: "Quantity", align: "other" },
  ]
  const rows = [
    ["¥1,234", "3.5 万", "12%", "", 45, 20, "A", "−1"],
    ["£ 3.1", "3 ms", "0.8‰", null, "USD", 40, "B", ""],
  ]
  const view = draw({ type: "table", columns, rows })
  for (const row of view.querySelectorAll("tr")) {
    expect(Array.from(row.cells, c => c.classList.contains("numeric"))).toEqual([
      true,
      true,
      true,
      false,
      false,
      false,
      true,
      true,
    ])
  }
  expect(Array.from(view.querySelectorAll("tbody td"), c => c.textContent)).toEqual(
    rows.flat().map(v => String(v ?? "")),
  )
})

it("renders sparse metrics and clamped progress without joining gaps or fabricating missing values", () => {
  const metric = { type: "metric", label: "趋势", value: 1 }
  const view = draw(
    { ...metric, trend: [-1e308, 0, null, 1e308, null] },
    { ...metric, trend: [null, 4, null] },
    { ...metric, trend: ["a", 1] },
    { type: "progress", label: "占比", max: 4, value: "3" },
    { type: "progress", value: 125, shape: "ring" },
    { type: "progress", value: null, shape: "ring" },
    { type: "progress", value: -1, max: -1 },
  )
  const path = view.querySelector(".dsh-ui-metric path")?.getAttribute("d")
  expect(path).toMatch(/^M[\d. ]+L[\d. ]+M[\d. ]+$/)
  expect(view.querySelectorAll(".dsh-ui-metric svg")).toHaveLength(1)
  expect(Array.from(view.querySelectorAll(".dsh-ui-progress"), e => e.textContent)).toEqual([
    "占比75%",
    "100%",
    "—",
    "0%",
  ])
  expect(view.querySelectorAll("circle[stroke-dasharray]")).toHaveLength(1)
  expect(view.querySelector("circle[stroke-dasharray]")?.getAttribute("stroke-dasharray")).toBe("100 100")
})

it("accepts bounded layout and text styles while ignoring arbitrary CSS and masking escaped values", () => {
  const suspect = "url(https://example.invalid/pixel)"
  const view = draw(
    {
      type: "row",
      style: { card: "tinted", background: "accent", columns: [2, 3] },
      children: [
        {
          type: "text",
          style: { weight: "semibold", size: "title", align: "end", color: "#ffffff", italic: true },
          spans: [
            { text: "运行", mono: true },
            { text: "中", color: "green", background: "blue" },
          ],
        },
        {
          type: "text",
          text: "第二列",
          style: {
            background: suspect,
            color: suspect,
            size: "100vh",
            position: "fixed",
            align: "center",
            underline: true,
          },
        },
      ],
    },
    { type: "metric", style: { size: "display", weight: "bold" }, label: "速度", value: 10 },
    { type: "codeBlock", code: "password=" + "fictional" },
  )
  const outer = view.querySelector<HTMLElement>(".dsh-ui-panel")!
  expect(outer.style.gap).toBe("8px")
  expect(outer.style.padding).toBe("12px")
  const rich = view.querySelector<HTMLElement>(".dsh-ui-rich")!
  expect(rich.style.fontSize).toBe("24px")
  expect(rich.style.fontWeight).toBe("600")
  expect(rich.style.flexGrow).toBe("2")
  expect(rich.style.textAlign).toBe("end")
  expect(rich.textContent).toBe("运行中")
  expect(view.querySelector<HTMLElement>(".dsh-ui-metric strong")?.style.fontSize).toBe("28px")
  expect(view.outerHTML).not.toMatch(/fictional|https:\/\/example|100vh|fixed/)
  expect(view.querySelector("pre code")?.textContent).toContain("••••••")
})
