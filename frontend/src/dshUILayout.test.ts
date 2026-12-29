// @vitest-environment jsdom
import { afterEach, expect, it, vi } from "vitest"
import { ChatHistory } from "./chatHistory"
import { assistantMarkdown } from "./dshUI"
import { setReplyCard } from "./dshUIReply"
import { applyLanguage } from "./i18n"
import { mountReplay } from "./tools/replay"

const api = vi.hoisted(() => ({ send: vi.fn(), answer: vi.fn() }))
vi.mock("./api", () => ({ api }))
vi.mock("@wailsio/runtime", () => ({ System: { IsMobile: () => false } }))
vi.mock("../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => ({}))

const fence = (raw: unknown) => "~~~dsh-ui\n" + JSON.stringify(raw) + "\n~~~"
const text = (text: string) => ({ type: "text", text })
const section = (label: unknown, ...children: unknown[]) => ({ label, children })
const tabs = (...items: unknown[]) => ({ type: "tabs", v: 2, items })
const q = (root: Element, selector: string) => root.querySelector<HTMLButtonElement>(selector)!
const tabList = (root: Element) => [...root.querySelectorAll<HTMLButtonElement>("[role=tab]")]
const panel = (button: HTMLElement) => document.getElementById(button.getAttribute("aria-controls")!)!
const plus = (root: Element) => q(root, "[data-kind=stepper] button:last-child")
function draw(raw: unknown) {
  const body = assistantMarkdown(fence(raw))
  document.body.append(body)
  return body
}
afterEach(async () => {
  document.body.replaceChildren()
  expect(api.send).not.toHaveBeenCalled()
  expect(api.answer).not.toHaveBeenCalled()
  await applyLanguage("zh")
})

// dsh_ui_live_test.dart and the shared structureFixture in plugin_controls_fixtures.dart.
it("prioritizes v2 over genui, with one selected panel, distinct ids and keyboard navigation", () => {
  const root = tabs(section("Overview", text("First tab")), section("Details", text("Second tab")))
  const a = draw(root),
    b = draw(root)
  const [first, second] = tabList(a)
  expect(panel(first).textContent?.trim()).toBe("First tab")
  expect(panel(second).hidden).toBe(true)
  expect(panel(first).getAttribute("aria-labelledby")).toBe(first.id)
  expect(first.tabIndex).toBe(0)
  expect(second.tabIndex).toBe(-1)
  second.click()
  expect(document.activeElement).toBe(second)
  expect(panel(first).hidden).toBe(true)
  expect(panel(second).textContent?.trim()).toBe("Second tab")
  expect(tabList(b)[0].id).not.toBe(first.id)
  expect(panel(tabList(b)[0]).hidden).toBe(false)
  for (const [key, index] of [
    ["ArrowRight", 0],
    ["ArrowLeft", 1],
    ["Home", 0],
    ["End", 1],
  ] as const) {
    document.activeElement!.dispatchEvent(new KeyboardEvent("keydown", { key }))
    expect(document.activeElement).toBe(tabList(a)[index])
    expect(tabList(a)[index].getAttribute("aria-selected")).toBe("true")
  }
  const legacy = draw({ type: "tabs", tabs: [{ label: "Read", items: [{ type: "text", content: "legacy" }] }] })
  expect(legacy.querySelector(".dsh-ui-tabs")).toBeNull()
  expect(legacy.querySelector("summary")?.textContent).toBe("Read")
})

it("expands only the first accordion item initially and lets other items stay open independently", () => {
  const root = draw({
    v: 2,
    type: "stack",
    children: [
      { type: "collapsible", label: "Folded content", children: [text("Revealed content")] },
      {
        type: "accordion",
        expanded: true,
        items: [section("Group A", text("Group A content")), section("Group B", text("Group B content"))],
      },
    ],
  })
  const [fold, first, second] = root.querySelectorAll<HTMLButtonElement>(".dsh-ui-fold")
  expect(panel(fold).hidden).toBe(true)
  expect(panel(first).hidden).toBe(false)
  expect(panel(second).hidden).toBe(true)
  fold.click()
  second.click()
  expect(panel(fold).textContent?.trim()).toBe("Revealed content")
  expect(panel(first).hidden || panel(second).hidden).toBe(false)
  first.click()
  expect(first.getAttribute("aria-expanded")).toBe("false")
  expect(panel(second).hidden).toBe(false)
})

const budget = {
  ...tabs(
    section("Edit", {
      type: "grid",
      columns: { $: "data.count" },
      children: [
        { type: "stepper", label: "Count", bind: "count", value: 2, min: 1, max: 5 },
        { type: "toggle", label: "other", bind: "other", onChange: { id: "ignored" } },
      ],
    }),
    section(
      { "=": "count", prefix: "Count " },
      {
        type: "accordion",
        items: [section("Result", { type: "metric", label: "Total", value: { "=": "total" } })],
      },
    ),
  ),
  calc: { total: "count*25" },
}
it("redraws nested controls, bound section labels and grid columns without replacing the active editor", () => {
  const root = draw(budget)
  const grid = q(root, ".dsh-ui-cell-grid")
  expect(grid.children).toHaveLength(2)
  expect(grid.style.getPropertyValue("--dsh-columns")).toBe("2")
  const [first, second] = tabList(root)
  const count = plus(root)
  count.click()
  expect(plus(root)).toBe(count)
  expect(grid.style.getPropertyValue("--dsh-columns")).toBe("3")
  expect(second.textContent).toBe("Count 3")
  second.click()
  const fold = q(root, ".dsh-ui-fold")
  fold.click()
  count.click()
  expect(q(root, ".dsh-ui-metric strong").textContent).toBe("75")
  first.click()
  count.click()
  count.click()
  expect(grid.style.getPropertyValue("--dsh-columns")).toBe("4")
  second.click()
  expect(panel(fold).hidden).toBe(false)
  expect(q(root, ".dsh-ui-metric strong").textContent).toBe("125")
  expect(q(root, ".dsh-ui-source code").textContent?.trim()).toBe(JSON.stringify(budget))
})

it("retains open folds and selection for an unchanged card in the same host scope only", async () => {
  const history = new ChatHistory(
    document.createElement("div"),
    document.createElement("button"),
    vi.fn(),
    vi.fn(),
  )
  history.clear("a")
  document.body.append(history.root)
  const paint = (scope: string) =>
    history.snapshot({
      sessionId: "a",
      scope,
      type: "snapshot",
      messages: [{ role: "assistant", text: fence(budget), seq: 1 }],
    })
  paint("one")
  plus(history.root).click()
  tabList(history.root)[1].click()
  q(history.root, ".dsh-ui-fold").click()
  await applyLanguage("en")
  history.relabel()
  paint("one")
  expect(tabList(history.root)[1].getAttribute("aria-selected")).toBe("true")
  expect(q(history.root, ".dsh-ui-fold").getAttribute("aria-expanded")).toBe("true")
  expect(q(history.root, ".dsh-ui-metric strong").textContent).toBe("75")
  paint("two")
  expect(tabList(history.root)[0].getAttribute("aria-selected")).toBe("true")
  expect(q(history.root, ".dsh-ui-fold").getAttribute("aria-expanded")).toBe("false")
  expect(q(history.root, ".dsh-ui-metric strong").textContent).toBe("50")
})

it("never resolves user data as a component tree or invokes actions within a hidden section", () => {
  const input = { type: "toggle", label: "a", bind: "a" }
  for (const raw of [
    { ...tabs(), data: { items: [section("Injected", input)] }, items: { $: "data.items" } },
    { ...tabs({ label: "x", children: { $: "data.fields" } }), data: { fields: [input] } },
    { ...tabs(section("X", { $: "data.field" })), data: { field: input } },
    tabs(section("A", input), section("B", input)),
    tabs(section("A"), section("B", { ...text("ignored"), action: { id: "ignored" } })),
    { v: 2, type: "form", children: [tabs(section("A", { type: "form", children: [input] }))] },
  ]) {
    const body = draw(raw)
    expect(body.querySelector(".dsh-ui-card")).toBeNull()
    expect(q(body, "pre code").textContent?.trim()).toBe(JSON.stringify(raw))
  }
  const safe = draw(tabs(section("<img src=x> token=synthetic", text("hello"))))
  expect(tabList(safe)[0].textContent).not.toContain("synthetic")
  expect(safe.querySelector("img,script,a")).toBeNull()
})

it("uses the live profile for v2 and counts headers, hidden children, nesting and all 32 input slots", () => {
  const many = (length: number) => Array(length).fill(text("z"))
  const grid = (n: number) => ({ type: "grid", children: many(n) })
  const full = (n: number) => tabs(section("A", grid(24), grid(24)), section("B", grid(24), ...many(n)))
  const nested = (count: number) =>
    Array.from({ length: count }).reduce<unknown>(
      child => ({ type: "collapsible", children: [child] }),
      text("deep"),
    )
  const fields = (count: number) =>
    tabs(
      section("A", ...Array(16).fill({ type: "toggle", label: "X" })),
      section("B", ...Array(count).fill({ type: "toggle", label: "Y" })),
    )
  for (const raw of [full(2), tabs(...Array(8).fill(section("A"))), tabs(section("A", nested(6))), fields(16)])
    expect(draw(raw).querySelector(".dsh-ui-card")).not.toBeNull()
  for (const raw of [
    full(3),
    tabs(...Array(9).fill(section("A"))),
    tabs(section("A", nested(7))),
    fields(17),
    tabs(section("A", grid(25))),
  ])
    expect(draw(raw).querySelector(".dsh-ui-card")).toBeNull()
})

it("allows only a visible reply and keeps replay navigation local and unsent", () => {
  const raw = tabs(section("Choice", { type: "options", options: ["yes", "no"] }), section("Other", text("two")))
  const body = draw(raw)
  const send = vi.fn()
  setReplyCard(q(body, ".dsh-ui-card"), { mode: "live", send })
  q(body, ".dsh-ui-options button").click()
  tabList(body)[1].click()
  q(body, ".dsh-ui-reply-submit").click()
  expect(send).not.toHaveBeenCalled()
  tabList(body)[0].click()
  q(body, ".dsh-ui-reply-submit").click()
  expect(send).toHaveBeenCalledOnce()
  const parent = document.createElement("div")
  document.body.append(parent)
  const dispose = mountReplay(parent, {
    v: 2,
    schema: 1,
    title: "replay",
    start: "",
    assets: {},
    thinking: false,
    tools: false,
    entries: [{ type: "reply", t: 1, text: fence(raw) }],
  })
  tabList(parent)[1].click()
  expect(panel(tabList(parent)[1]).hidden).toBe(false)
  tabList(parent)[0].click()
  expect(q(parent, ".dsh-ui-reply-submit").hidden).toBe(true)
  expect(q(parent, ".dsh-ui-options button").disabled).toBe(true)
  dispose()
})
