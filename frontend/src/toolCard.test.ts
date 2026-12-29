// @vitest-environment jsdom
import { afterEach, expect, it, vi } from "vitest"
import fixture from "../../app/test/plugins/view/fixtures/live_tool_card.jsonl?raw"
import { ChatHistory } from "./chatHistory"
import { conversationText } from "./exportContent"

const api = vi.hoisted(() => ({ send: vi.fn(), answer: vi.fn(), history: vi.fn() }))
vi.mock("./api", () => ({ api }))
vi.mock("../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => ({}))
const text = { type: "text", text: "safe" }
const makeHistory = () =>
  new ChatHistory(document.createElement("div"), document.createElement("button"), vi.fn(), vi.fn())
afterEach(() => {
  expect(api.send).not.toHaveBeenCalled()
  expect(api.answer).not.toHaveBeenCalled()
  vi.unstubAllGlobals()
  vi.clearAllMocks()
  document.body.replaceChildren()
})

it("shows the original DSH headless weather card beside the tool detail on live updates and history pages", async () => {
  const event = fixture
    .trim()
    .split("\n")
    .map(line => JSON.parse(line))
    .find(e => e.type === "tool/result")
  const toolView = event.data.meta["dsh-go/view"]
  const m = { role: "tool", seq: event.seq, toolView, text: "ordinary output" }
  const history = makeHistory()
  history.clear("session")
  history.append(m)
  function check() {
    const row = history.root.querySelector(".message.tool")!
    expect(row.querySelector(".dsh-plugin-view > .dsh-ui-title")?.textContent).toBe("东京 · 今天")
    expect(row.querySelectorAll(".dsh-ui-metric")[1].textContent).toContain("14°")
    expect(row.querySelector(".dsh-ui-progress")?.textContent).toContain("降水概率60%")
    expect(row.querySelector("details pre")?.textContent).toBe(m.text)
    expect(row.querySelector("details")?.open).toBe(false)
    expect(row.querySelector(".dsh-ui-source,.dsh-ui-reply")).toBeNull()
    const exported = conversationText("Title", history.messages, true, true)
    expect(exported).toContain(m.text)
    expect(exported).not.toMatch(/东京|14°|dsh-go\/view/)
  }
  check()
  const session = { type: "snapshot" as const, sessionId: "session", scope: "host" }
  history.snapshot({ ...session, messages: [m] })
  check()
  history.snapshot({
    ...session,
    messages: [{ role: "assistant", text: "later", seq: 23 }],
    beforeSeq: 23,
    hasMore: true,
  })
  api.history.mockResolvedValueOnce({ messages: [m], beforeSeq: m.seq, hasMore: false })
  history.root.querySelector<HTMLButtonElement>(".older")!.click()
  await vi.waitFor(() => expect(history.hasMore).toBe(false))
  check()
  history.clear("other-session")
  expect(history.root.querySelector(".dsh-plugin-view")).toBeNull()
})

it("ignores plugin metadata on other roles, running tools and failed results and preserves unsupported output", () => {
  const history = makeHistory()
  history.clear("session")
  const m = { role: "tool", text: "ordinary", toolView: text }
  ;[
    { ...m, role: "assistant" },
    { ...m, role: "user" },
    { ...m, toolStart: true },
    { ...m, toolFailed: true },
    { ...m, toolView: { type: "missing" } },
  ].forEach((msg, seq) => history.append({ ...msg, seq }))
  expect(history.root.querySelector(".dsh-plugin-view")).toBeNull()
  expect(history.root.querySelectorAll(".tool details")).toHaveLength(3)
  history.append({ ...m, text: "", seq: 5 })
  expect(history.root.querySelector(".dsh-plugin-view")?.textContent).toContain("safe")
  expect(history.root.querySelector('[data-seq="5"] details')).toBeNull()
})
