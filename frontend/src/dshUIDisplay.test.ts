// @vitest-environment jsdom
import { expect, it } from "vitest"
import { assistantMarkdown } from "./dshUI"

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
