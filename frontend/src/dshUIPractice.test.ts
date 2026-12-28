// @vitest-environment jsdom
import { afterEach, expect, it, vi } from "vitest"
import { ChatHistory } from "./chatHistory"
import { assistantMarkdown } from "./dshUI"
import { applyLanguage, languages, tr } from "./i18n"
import { mountReplay } from "./tools/replay"

const api = vi.hoisted(() => ({ send: vi.fn(), answer: vi.fn(), history: vi.fn() }))
vi.mock("./api", () => ({ api }))
vi.mock("@wailsio/runtime", () => ({ System: { IsMobile: () => false } }))
vi.mock("../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => ({}))

const quiz = {
  type: "quiz",
  question: "1 + 1 = ?",
  options: ["1", "", { label: "2" }, "3"],
  answer: 2,
  explain: "**Two**.",
}
const multi = { type: "quiz", text: "Pick", options: ["A", "B", "C"], correct: [" C ", 0, 0] }
const list = {
  type: "checklist",
  items: ["Keys", { label: "Battery", detail: "Charged", done: true }, "", { text: "Umbrella" }],
}
const fence = (node: unknown) => "~~~dsh-ui\n" + JSON.stringify(node) + "\n~~~"
const draw = (node: unknown) => assistantMarkdown(fence(node))
const buttons = (view: Element) => view.querySelectorAll<HTMLButtonElement>(".dsh-ui-option")
const q = <T extends Element = HTMLButtonElement>(view: Element, selector: string) =>
  view.querySelector<T>(selector)!
const count = (view: Element) => q(view, ".dsh-ui-checklist output").textContent
function conversation() {
  const history = new ChatHistory(
    document.createElement("div"),
    document.createElement("button"),
    vi.fn(),
    vi.fn(),
  )
  history.clear("a")
  return history
}
afterEach(async () => {
  expect(api.send).not.toHaveBeenCalled()
  expect(api.answer).not.toHaveBeenCalled()
  document.body.replaceChildren()
  vi.clearAllMocks()
  await applyLanguage("zh")
})

it("uses original numeric indexes across skipped options, checks once and offers a local retry", () => {
  const view = draw(quiz)
  const options = buttons(view)
  const verdict = q(view, ".dsh-ui-verdict")
  expect(options).toHaveLength(3)
  expect(verdict.textContent).toBe("")
  expect(q(view, ".dsh-ui-check").hidden).toBe(true)
  options[2].click()
  expect(verdict.textContent).toContain("正确答案：2")
  expect(verdict.querySelector(":scope > .markdown strong")?.textContent).toBe("Two")
  expect(options[1].dataset.tone).toBe("good")
  expect(options[2].getAttribute("aria-label")).toContain("再想想")
  expect([...options].every(x => x.disabled)).toBe(true)
  options[1].click()
  expect(verdict.textContent).toContain("正确答案")
  q(view, ".dsh-ui-retry").click()
  expect(verdict.textContent).toBe("")
  options[1].click()
  expect(verdict.textContent).toContain("答对了")
  expect(view.querySelector(".dsh-ui-source code")?.textContent?.trim()).toBe(JSON.stringify(quiz))
})

it("requires an exact multi-pick set, using source order for the answer and waiting for a check", () => {
  const view = draw(multi)
  const options = buttons(view)
  const check = q(view, ".dsh-ui-check")
  const verdict = q(view, ".dsh-ui-verdict")
  expect(check.hidden).toBe(true)
  options[2].click()
  expect(check.hidden).toBe(false)
  expect(options[2].getAttribute("aria-pressed")).toBe("true")
  options[2].click()
  expect(check.hidden).toBe(true)
  check.click()
  expect(verdict.textContent).toBe("")
  options.forEach(x => x.click())
  expect(verdict.textContent).toBe("")
  check.click()
  expect(verdict.textContent).toBe("正确答案：A · C")
  q(view, ".dsh-ui-retry").click()
  options[2].click()
  options[0].click()
  check.click()
  expect(verdict.textContent).toBe("答对了")
})

it("matches a full option label before clipping and keeps numeric strings distinct from indices", () => {
  const long = "x".repeat(215)
  const view = draw({ type: "quiz", title: "Q", options: ["1", 2, long], answers: ["1", long] })
  const options = buttons(view)
  expect(options[2].textContent).toContain("x".repeat(200) + "…")
  options[0].click()
  options[2].click()
  q(view, ".dsh-ui-check").click()
  expect(q(view, ".dsh-ui-verdict").textContent).toBe("答对了")
})

it("tracks completed lines, details and counts, and clears even initially completed rows", () => {
  const view = draw(list)
  document.body.append(view)
  const inputs = view.querySelectorAll<HTMLInputElement>(".dsh-ui-checklist input")
  expect(inputs).toHaveLength(3)
  expect(inputs[1].checked).toBe(true)
  expect(inputs[1].labels?.[0].textContent).toContain("Charged")
  expect(count(view)).toBe("1/3")
  inputs[0].click()
  inputs[2].click()
  expect(count(view)).toBe("3/3")
  expect(q<HTMLProgressElement>(view, "progress").value).toBe(3)
  expect(q(view, ".dsh-ui-checklist strong").textContent).toBe("全部完成")
  q(view, ".dsh-ui-clear").click()
  expect(count(view)).toBe("0/3")
  expect(q(view, ".dsh-ui-clear").hidden).toBe(true)
  expect([...inputs].some(x => x.checked)).toBe(false)
})

it("counts only real rows up to the original checklist limit and keeps all input in the source", () => {
  const view = draw({
    type: "checklist",
    label: "Trip",
    options: [null, { text: "Boots", checked: true }, ...Array(30).fill("A"), "last"],
  })
  expect(count(view)).toBe("1/30")
  expect(q(view, ".dsh-ui-checklist").textContent).toContain("只显示前 30 项")
  expect(q(view, ".dsh-ui-checklist").textContent).not.toContain("last")
  expect(q(view, ".dsh-ui-source").textContent).toContain("last")
})

it.each([
  { ...quiz, options: ["A", ""] },
  { ...quiz, answer: 1 },
  { ...quiz, options: Array.from({ length: 9 }, (_, i) => String(i)), answer: [0, 8] },
  { ...quiz, options: Array.from({ length: 9 }, (_, i) => String(i)), answer: [0, "8"] },
  { ...list, items: [] },
  { ...list, items: [null, "", {}] },
  { ...list, bind: "session" },
  { ...quiz, action: { id: "reply" } },
  [list, { type: "submit" }],
])("keeps broken or active cards as copyable source (%#)", node => {
  const view = draw(node)
  expect(view.querySelector(".dsh-ui-card")).toBeNull()
  expect(view.querySelector("pre code")?.textContent?.trim()).toBe(JSON.stringify(node))
})

it("masks decoded fields and treats explanations as inert Markdown, including nested cards", () => {
  const unsafe = "<img src=x onerror=boom>"
  const text = fence([
    {
      ...quiz,
      options: [unsafe, "token=sample"],
      answer: 1,
      explanation: "**hint** [go](https://example.invalid) ![alt](image)\n\n" + fence(list),
      explain: null,
    },
    { ...list, items: [{ label: unsafe, detail: "token=sample" }] },
  ]).replaceAll("token=", "token\\u003d")
  const view = assistantMarkdown(text)
  buttons(view)[0].click()
  expect(q(view, ".dsh-ui-verdict").textContent).toContain("token=••••••")
  expect(q(view, ".dsh-ui-checklist small").textContent).toBe("token=••••••")
  expect(view.querySelector(".dsh-ui-verdict .markdown strong")?.textContent).toBe("hint")
  expect(view.querySelectorAll(".dsh-ui-card")).toHaveLength(1)
  expect(view.querySelector("script,img,a,iframe,[onerror],[onclick]")).toBeNull()
})

it("preserves independent answers per message, card and node across snapshots and language changes", async () => {
  const history = conversation()
  const card = fence([quiz, multi, list, list])
  const text = card + "\n\n" + card
  const messages = [1, 2].map(seq => ({ role: "assistant", seq, text }))
  const snapshot = () => history.snapshot({ type: "snapshot", sessionId: "a", scope: "host", messages })
  snapshot()
  const cards = () => history.root.querySelectorAll(".dsh-ui-card")
  const active = () => cards()[1]
  const oldButtons = buttons(active())
  oldButtons[1].click()
  oldButtons[3].click()
  q(active(), ".dsh-ui-clear").click()
  q<HTMLDetailsElement>(active(), ".dsh-ui-source").open = true
  snapshot()
  await applyLanguage("en")
  history.relabel()
  expect(q(active(), ".dsh-ui-verdict").textContent).toContain("Correct")
  expect(buttons(active())[3].getAttribute("aria-pressed")).toBe("true")
  expect([...active().querySelectorAll("output")].map(el => el.textContent)).toEqual(["0/3", "1/3"])
  expect(active().querySelector(".dsh-ui-source[open]")).not.toBeNull()
  for (const index of [0, 2, 3]) {
    expect(q(cards()[index], ".dsh-ui-verdict").textContent).toBe("")
    expect(count(cards()[index])).toBe("1/3")
  }
  oldButtons[3].click()
  snapshot()
  expect(buttons(active())[3].getAttribute("aria-pressed")).toBe("true")
  expect(history.messages).toEqual(messages)
})

it("does not shift ticks between identical cards when a sibling becomes invalid", () => {
  const history = conversation()
  const show = (first: unknown) =>
    history.snapshot({
      type: "snapshot",
      sessionId: "a",
      scope: "host",
      messages: [{ seq: 4, role: "assistant", text: fence(first) + "\n\n" + fence(list) }],
    })
  show(list)
  q(history.root, ".dsh-ui-clear").click()
  show({ ...list, items: [] })
  expect(count(history.root)).toBe("1/3")
  q(history.root, ".dsh-ui-clear").click()
  show(list)
  expect([...history.root.querySelectorAll("output")].map(el => el.textContent)).toEqual(["1/3", "0/3"])
})

it("drops old answers when the source, host or session changes, including after suspension", () => {
  const history = conversation()
  function show(scope: string, node: object, sessionId = "a") {
    history.snapshot({
      type: "snapshot",
      sessionId,
      scope,
      messages: [{ role: "assistant", seq: 1, text: fence(node) }],
    })
    expect(count(history.root)).toBe("1/3")
    q(history.root, ".dsh-ui-clear").click()
    expect(count(history.root)).toBe("0/3")
  }
  const updated = { ...list, label: "New" }
  show("host", list)
  show("host", updated)
  show("other", updated)
  history.suspend()
  show("other", updated)
  history.clear("b")
  show("other", updated, "b")
})

it("keeps replay interaction separate from history and never changes the recording", () => {
  const history = conversation()
  const text = fence([quiz, list])
  history.append({ role: "assistant", seq: 8, text })
  buttons(history.root)[1].click()
  const recording = {
    v: 2,
    schema: 1,
    title: "Replay",
    start: "",
    assets: {},
    thinking: false,
    tools: false,
    entries: [
      { type: "user", t: 0, text },
      { type: "reply", t: 1, text },
    ],
  }
  const replay = document.createElement("div")
  const stop = mountReplay(replay, recording)
  expect(replay.querySelectorAll(".dsh-ui-card")).toHaveLength(1)
  expect(q(replay, ".dsh-ui-verdict").textContent).toBe("")
  buttons(replay)[2].click()
  q(replay, ".dsh-ui-clear").click()
  expect(count(replay)).toBe("0/3")
  expect(count(history.root)).toBe("1/3")
  expect(q(history.root, ".dsh-ui-verdict").textContent).toContain("答对了")
  expect(recording.entries[1].text).toBe(text)
  stop()
})

it("translates local actions and outcomes in all six languages", async () => {
  for (const code of Object.keys(languages)) {
    await applyLanguage(code)
    const view = draw([multi, list])
    expect(q(view, ".dsh-ui-clear").textContent).toBe(tr("清空勾选"))
    expect(q(view, ".dsh-ui-check").textContent).toBe(tr("核对答案"))
    buttons(view)[1].click()
    q(view, ".dsh-ui-check").click()
    expect(q(view, ".dsh-ui-verdict").textContent).toBe(tr("正确答案：{0}", "A · C"))
    expect(q(view, ".dsh-ui-retry").textContent).toBe(tr("再试一次"))
  }
})
