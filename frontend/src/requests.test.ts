// @vitest-environment jsdom
import { afterEach, expect, test, vi } from "vitest"
import { requestCard, updateApproval, relabelRequest } from "./requests"
import { applyLanguage, tr } from "./i18n"
import type { ChatEvent } from "./api"

const respond = vi.hoisted(() => vi.fn())
vi.mock("./api", () => ({ api: { respond } }))

const approval: ChatEvent = {
  sessionId: "session",
  type: "approval",
  toolName: "bash",
  eventId: "occurrence",
  callId: "call",
  reason: "fallback",
  displayReason: { en: "review", zh: "请核对", es: "Revisar" },
}
afterEach(async () => {
  document.body.replaceChildren()
  respond.mockReset()
  await applyLanguage("zh")
})

test("late tool details update an approval in place and are rendered as masked literal text", async () => {
  const card = requestCard(approval)
  document.body.append(card)
  const accept = card.querySelector<HTMLButtonElement>(".primary")!
  expect(card.textContent).toContain("主机暂未提供")
  expect(accept.disabled).toBe(false)
  expect(card.textContent).toContain("请核对")
  const details = {
    description: "<script>plain</script>",
    command: "fixture --password 'not visible'\nnext",
    path: "dir/path",
  }
  updateApproval(card, { ...approval, eventId: "other", approval: details })
  expect(card.textContent).not.toContain("fixture")
  updateApproval(card, { ...approval, approval: details })
  expect(card.querySelector(".primary")).toBe(accept)
  expect(card.textContent).toContain("fixture --password ••••••\nnext")
  expect(card.textContent).toContain("dir/path")
  expect(card.textContent).not.toContain("主机暂未提供")
  expect(card.textContent).toContain("<script>plain</script>")
  expect(card.querySelector("script")).toBeNull()
  expect(card.innerHTML).not.toContain("not visible")
  card.dispatchEvent(new Event("submit", { cancelable: true }))
  expect(respond).not.toHaveBeenCalled()
  accept.click()
  await applyLanguage("es")
  relabelRequest(card)
  expect(card.textContent).toContain("Revisar")
  expect(card.textContent).toContain(tr("正在等待主机确认…"))
  expect(accept.textContent).toBe(tr("仅允许这一次"))
  expect(accept.disabled).toBe(true)
  accept.click()
  expect(respond).toHaveBeenCalledExactlyOnceWith("occurrence", "allowed-once", [])
  await applyLanguage("ja")
  relabelRequest(card)
  expect(card.textContent).toContain("review")
})

test("locale changes keep question inputs, selected labels and custom text", async () => {
  const card = requestCard({
    type: "question",
    sessionId: "s",
    eventId: "question",
    questions: [{ id: "q", question: "choose", multiSelect: true, options: [{ label: "one" }, { label: "two" }] }],
  })
  document.body.append(card)
  const accept = card.querySelector<HTMLButtonElement>(".primary")!
  accept.click()
  expect(accept.disabled).toBe(true)
  expect(respond).not.toHaveBeenCalled()
  card.querySelector<HTMLButtonElement>(".question-custom")!.click()
  const custom = card.querySelector<HTMLInputElement>("input:not([type])")!
  const boxes = card.querySelectorAll<HTMLInputElement>("input[type=checkbox]")
  boxes[1].click()
  custom.value = "note"
  await applyLanguage("en")
  relabelRequest(card)
  expect(accept.disabled).toBe(false)
  expect(custom.placeholder).toBe(tr("其他回答"))
  expect(custom.value).toBe("note")
  expect(boxes[1].checked).toBe(true)
  accept.click()
  expect(respond).toHaveBeenCalledExactlyOnceWith("question", "answer", [
    { id: "q", selected: ["two"], custom: "note" },
  ])
})

test("an expired handle stays blocked, while a host refusal is user-retryable", async () => {
  const card = requestCard(approval)
  document.body.append(card)
  const deny = card.querySelector<HTMLButtonElement>("button")!
  respond
    .mockRejectedValueOnce(new Error("retry manually"))
    .mockRejectedValueOnce(new Error("dsh/request-not-pending"))
  deny.click()
  await vi.waitFor(() => expect(deny.disabled).toBe(false))
  expect(card.textContent).toContain("retry manually")
  deny.click()
  await vi.waitFor(() => expect(card.textContent).toContain("请求已失效"))
  await applyLanguage("es")
  relabelRequest(card)
  expect(card.textContent).toContain(tr("请求已失效，请查看当前主机上的待处理请求。"))
  expect(deny.disabled).toBe(true)
  deny.click()
  expect(respond).toHaveBeenCalledTimes(2)
  expect(respond).toHaveBeenLastCalledWith("occurrence", "rejected", [])
})
