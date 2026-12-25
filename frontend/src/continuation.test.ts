// @vitest-environment jsdom
import { afterEach, expect, test, vi } from "vitest"
import { ChatHistory } from "./chatHistory"
import { applyLanguage, tr } from "./i18n"

const retry = vi.hoisted(() => vi.fn())
vi.mock("./api", () => ({ api: { continueConversation: retry } }))

afterEach(async () => {
  document.body.replaceChildren()
  retry.mockReset()
  await applyLanguage("zh")
})

function chat() {
  const status = vi.fn()
  const history = new ChatHistory(document.createElement("div"), document.createElement("button"), vi.fn(), status)
  document.body.append(history.root)
  history.clear("session")
  const open = (scope: string) =>
    history.snapshot({
      type: "snapshot",
      sessionId: "session",
      scope,
      messages: [{ role: "system", text: "fixture failure", seq: 0 }],
    })
  const action = () => history.root.querySelector<HTMLButtonElement>(".continue-turn")
  open("first")
  return { history, status, action, open }
}

test("only the live, idle, last failure gets the Host's action", async () => {
  const { history, status, action } = chat()
  history.continuation.offer("expired", 0)
  history.setIdle(true)
  expect(action()).toBeNull()
  history.continuation.offer("first", 1)
  expect(action()).toBeNull()
  history.setIdle(false)
  history.continuation.offer("first", 0)
  expect(action()).toBeNull()
  history.setIdle(true)
  expect(action()?.textContent).toBe(tr("重试此回合"))
  let complete!: () => void
  retry.mockReturnValue(new Promise<void>(resolve => (complete = resolve)))
  const first = action()!
  first.click()
  first.click()
  expect(retry).toHaveBeenCalledExactlyOnceWith("session", "first", 0)
  await applyLanguage("es")
  history.relabel()
  expect(action()?.disabled).toBe(true)
  expect(action()?.textContent).toBe(tr("正在等待主机确认…"))
  complete()
  await vi.waitFor(() => expect(action()).toBeNull())
  expect(history.root.textContent).toContain("fixture failure")
  expect(status).not.toHaveBeenCalled()
})

test("the control stream can revoke eligibility or offer a failure before follow appends it", () => {
  const { history, action } = chat()
  history.setIdle(true)
  history.continuation.offer("first", 0)
  const retired = action()!
  history.continuation.offer("first")
  expect(action()).toBeNull()
  retired.click()
  expect(retry).not.toHaveBeenCalled()
  history.continuation.offer("first", 3)
  history.append({ role: "user", text: "test", seq: 2 })
  expect(action()).toBeNull()
  history.append({ role: "system", text: "second failure", seq: 3 })
  expect(action()?.closest("article")?.dataset.seq).toBe("3")
  history.append({ role: "assistant", text: "reply", seq: 4 })
  expect(action()).toBeNull()
})

test("explicit refusal preserves the original error, uncertain delivery never triggers another send", async () => {
  const { history, status, action } = chat()
  history.setIdle(true)
  history.continuation.offer("first", 0)
  retry
    .mockRejectedValueOnce(new Error("session/agent-busy"))
    .mockRejectedValueOnce(new Error("session/continuation-unknown"))
  action()!.click()
  await vi.waitFor(() => expect(status).toHaveBeenCalledWith(expect.stringContaining("session/agent-busy")))
  expect(action()!.disabled).toBe(false)
  expect(history.root.textContent).toContain("fixture failure")
  expect(retry).toHaveBeenCalledOnce()
  action()!.click()
  await vi.waitFor(() => expect(action()).toBeNull())
  expect(status).toHaveBeenLastCalledWith(tr("主机未确认重试结果，请先核对会话状态。"))
  expect(retry).toHaveBeenCalledTimes(2)
})

test("a late rejection from the previous connection cannot alter a replacement with identical IDs", async () => {
  const { history, status, action, open } = chat()
  let fail!: (reason: Error) => void
  const answer = new Promise<void>((_, reject) => (fail = reject))
  retry.mockReturnValue(answer)
  history.setIdle(true)
  history.continuation.offer("first", 0)
  action()!.click()
  history.suspend()
  expect(action()).toBeNull()
  open("second")
  history.setIdle(true)
  history.continuation.offer("first", 0)
  expect(action()).toBeNull()
  history.continuation.offer("second", 0)
  fail(new Error("dsh/disconnected"))
  await answer.catch(() => {})
  expect(action()?.disabled).toBe(false)
  expect(status).not.toHaveBeenCalled()
})
