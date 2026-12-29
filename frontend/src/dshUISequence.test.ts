// @vitest-environment jsdom
import { afterEach, expect, it, vi } from "vitest"
import { assistantMarkdown } from "./dshUI"
import { setReplyCard } from "./dshUIReply"
import { applyLanguage, languages, tr } from "./i18n"
import { streamMarkdown } from "./streamMarkdown"
import { mountReplay } from "./tools/replay"

const api = vi.hoisted(() => ({ send: vi.fn(), answer: vi.fn() }))
vi.mock("./api", () => ({ api }))
vi.mock("@wailsio/runtime", () => ({ System: { IsMobile: () => false } }))
vi.mock("../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => ({}))

const fence = (raw: unknown) => "~~~dsh-ui\n" + JSON.stringify(raw) + "\n~~~"
const q = (root: Element, selector: string) => root.querySelector<HTMLButtonElement>(selector)!
const section = (label: unknown, ...children: unknown[]) => ({ label, children })
const text = (text: string) => ({ type: "text", text })
const carousel = (...items: unknown[]) => ({ v: 2, type: "carousel", items })
const timeline = (...items: unknown[]) => ({ v: 2, type: "timeline", items })
const active = (root: Element) => q(root, ".dsh-ui-carousel > section:not([hidden])")
const back = (root: Element) => q(root, ".dsh-ui-pager button:first-child")
const next = (root: Element) => q(root, ".dsh-ui-pager button:last-child")

function draw(raw: unknown) {
  const body = assistantMarkdown(fence(raw))
  document.body.append(body)
  return body
}
afterEach(async () => {
  document.body.replaceChildren()
  vi.useRealTimers()
  expect(api.send).not.toHaveBeenCalled()
  expect(api.answer).not.toHaveBeenCalled()
  await applyLanguage("zh")
})

// Flutter structureFixture, app/test/plugins/view/plugin_controls_fixtures.dart.
const slides = carousel(section("Page one", text("First page")), section("Page two", text("Second page")))
const log = timeline(section("Draft", text("Created locally")), section("Saved", text("Saved locally")))

it("paginates manually, announces the selected label and stops at either edge", () => {
  vi.useFakeTimers()
  const root = draw(slides)
  expect(back(root).disabled).toBe(true)
  expect(active(root).textContent).toContain("First page")
  vi.advanceTimersByTime(60000)
  expect(q(root, ".dsh-ui-position").getAttribute("aria-label")).toBe("Page one · 1 / 2")
  next(root).click()
  expect(q(root, ".dsh-ui-position").getAttribute("aria-label")).toBe("Page two · 2 / 2")
  expect(q(root, ".dsh-ui-dots .current")).toBe(q(root, ".dsh-ui-dots i:last-child"))
  expect(next(root).disabled).toBe(true)
  expect(document.activeElement).toBe(back(root))
  expect(active(root).textContent).toContain("Second page")
  back(root).click()
  expect(active(root).textContent).toContain("First page")
  const steps = draw(log)
  expect([...steps.querySelectorAll(".dsh-ui-section-timeline > li > span")].map(n => n.textContent)).toEqual([
    "1",
    "2",
  ])
  expect(steps.querySelector(".dsh-ui-section-timeline")?.textContent).toContain("Saved locally")
  expect(steps.querySelector(".dsh-ui-pager")).toBeNull()
})

it("recalculates active and inactive section titles, keeping inputs and local selection", () => {
  const root = draw(
    carousel(
      section({ "=": "x", prefix: "Cost " }, { type: "stepper", label: "Price", bind: "x", value: 7 }),
      section(
        "Receipt",
        timeline(
          section({ "=": "2*x", prefix: "Total " }, { type: "metric", label: "value", value: { "=": "x" } }),
        ),
      ),
    ),
  )
  const plus = q(root, ".dsh-ui-input button:last-child")
  plus.click()
  expect(q(root, ".dsh-ui-position").getAttribute("aria-label")).toBe("Cost 8 · 1 / 2")
  next(root).click()
  plus.click()
  expect(active(root).textContent).toContain("Total 16")
  expect(q(active(root), ".dsh-ui-metric strong").textContent).toBe("8")
  back(root).click()
  expect(q(root, ".dsh-ui-input button:last-child")).toBe(plus)
})

it("reviews all pages in forms, bringing invalid fields to their page without silently submitting", () => {
  const root = draw({
    v: 2,
    type: "form",
    children: [
      carousel(
        section("A", { type: "stepper", label: "Count", value: 3 }),
        section("B", timeline(section("Delivery", { type: "textField", label: "City", required: true }))),
      ),
    ],
  })
  const send = vi.fn()
  setReplyCard(q(root, ".dsh-ui-card"), { mode: "live", send })
  const review = q(root, ".dsh-ui-form-actions > button")
  review.click()
  const field = root.querySelector<HTMLInputElement>("input")!
  expect(document.activeElement).toBe(field)
  expect(active(root).contains(field)).toBe(true)
  field.value = "Rome"
  field.dispatchEvent(new Event("input"))
  back(root).click()
  review.click()
  expect(root.querySelectorAll(".dsh-ui-carousel > section:not([hidden])")).toHaveLength(2)
  expect(q(root, ".dsh-ui-pager").hidden).toBe(true)
  expect(q(root, ".dsh-ui-form-preview").textContent).toContain("Count=3；City=Rome")
  expect(send).not.toHaveBeenCalled()
  q(root, ".dsh-ui-form-preview .primary").click()
  expect(send).toHaveBeenCalledExactlyOnceWith(expect.stringContaining("Count=3；City=Rome"))
  expect(active(root).textContent).toContain("Count")
})

it("enforces the separate item budgets, even off screen, and never loads remote content", () => {
  const many = Array(24).fill(section("ok"))
  expect(draw(timeline(...many)).querySelectorAll(".dsh-ui-section-timeline > li")).toHaveLength(24)
  expect(draw(carousel(...many.slice(0, 8))).querySelectorAll(".dsh-ui-carousel > section")).toHaveLength(8)
  for (const raw of [
    timeline(...many, section("extra")),
    carousel(...many.slice(0, 9)),
    carousel(section("first"), section("link", { type: "image", src: "https://example.invalid/pixel" })),
    timeline(section("extra", { type: "actions", items: [{ action: "send" }] })),
    { ...carousel(), data: { sections: many }, items: { $: "data.sections" } },
  ])
    expect(draw(raw).querySelector(".dsh-ui-card")).toBeNull()
  const safe = draw(carousel(section("<script> token=synthetic", text("![X](https://example.invalid/pixel)"))))
  expect(active(safe).textContent).not.toContain("synthetic")
  expect(safe.querySelector("img,script,a,iframe")).toBeNull()
})

it("keeps incoming drafts inert and permits only local navigation in a read-only replay", () => {
  const card = carousel(section("one", text("1")), section("two", { type: "confirm" }))
  const message = fence(card)
  const host = document.createElement("div")
  document.body.append(host)
  for (const chunk of [message.slice(0, -3), message, message + "\n\ncontinuing"]) {
    streamMarkdown(host, chunk, true)
    expect(host.querySelector("button,.dsh-ui-card")).toBeNull()
  }
  const dispose = mountReplay(host, {
    v: 2,
    schema: 1,
    title: "Log",
    start: "",
    assets: {},
    thinking: false,
    tools: false,
    entries: [{ type: "reply", text: message, t: 1 }],
  })
  next(host).click()
  expect(q(active(host), ".dsh-ui-options button").disabled).toBe(true)
  expect(q(active(host), ".dsh-ui-reply-submit").hidden).toBe(true)
  dispose()
})

it("localizes the page controls in every language", async () => {
  for (const language of Object.keys(languages)) {
    await applyLanguage(language)
    const root = draw(slides)
    expect(back(root).getAttribute("aria-label")).toBe(tr("上一页"))
    expect(next(root).getAttribute("aria-label")).toBe(tr("下一页"))
  }
})
