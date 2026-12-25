// @vitest-environment jsdom
import { expect, it, vi } from "vitest"
import { ChatHistory } from "./chatHistory"

const api = vi.hoisted(() => ({ history: vi.fn() }))
vi.mock("./api", () => ({ api }))
vi.mock("../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => ({}))

const message = (seq: number) => ({ role: "assistant", text: "Answer " + seq, seq })
function snapshot() {
  const history = new ChatHistory(
    document.createElement("div"),
    document.createElement("button"),
    vi.fn(),
    vi.fn(),
  )
  history.clear("session")
  const messages = [message(2)]
  history.snapshot({
    type: "snapshot",
    sessionId: "session",
    scope: "host",
    beforeSeq: 2,
    hasMore: true,
    messages,
  })
  return { history, messages }
}

it("appends a reply without adding it to the original snapshot", () => {
  const { history, messages } = snapshot()
  history.append(message(3))
  expect(history.messages).toEqual([message(2), message(3)])
  expect(messages).toEqual([message(2)])
})

it("prepends older pages without mutating the original snapshot", async () => {
  const { history, messages } = snapshot()
  api.history.mockResolvedValueOnce({ messages: [message(1)], beforeSeq: 1, hasMore: false })
  history.root.querySelector<HTMLButtonElement>(".older")!.click()
  await vi.waitFor(() => expect(history.hasMore).toBe(false))
  expect(history.messages).toEqual([message(1), message(2)])
  expect(messages).toEqual([message(2)])
})
