// @vitest-environment jsdom
import { afterEach, expect, test, vi } from "vitest"
import fixture from "../../app/test/chat/fixtures/schedule_authorization_request.json?raw"
import { pendingQuestions, requestCard, relabelRequest } from "./requests"
import type { ChatEvent, Question } from "./api"
import type { QuestionDraft } from "./question"

const respond = vi.hoisted(() => vi.fn())
vi.mock("./api", () => ({ api: { respond } }))

const schedule: ChatEvent = { type: "question", sessionId: "s", eventId: "opaque", ...JSON.parse(fixture) }
const item = schedule.questions![0]
function mount(event = schedule, draft?: QuestionDraft) {
  const card = requestCard(event, undefined, draft)
  document.body.replaceChildren(card)
  const accept = card.querySelector<HTMLButtonElement>(".primary")!
  const pick = card.querySelector<HTMLInputElement>("[type=radio]")!
  const custom = card.querySelector<HTMLInputElement>("input:not([type])")
  const toggle = card.querySelector<HTMLButtonElement>(".question-custom")
  return { card, accept, pick, custom, toggle }
}
afterEach(() => {
  document.body.replaceChildren()
  respond.mockReset()
})

test("Flutter 定时授权原夹具展示完整正文及未知字段，显式选择后手动提交", () => {
  const { card, accept, pick, custom, toggle } = mount()
  const body = card.querySelector<HTMLElement>(".schedule-question")!
  const json = JSON.parse(item.question.split("\n\n").at(-1)!)
  expect(body.textContent).toContain(json.task.record.prompt)
  expect(body.textContent).toContain("合成每日检查")
  expect(body.textContent).toContain("Asia/Shanghai")
  expect(body.textContent).toContain("deliveryHistory")
  expect(body.textContent).toContain("null")
  expect(body.textContent).toContain("visible\\u202ekey")
  expect(body.textContent).toContain("visible\\u2066value")
  expect(body.textContent).not.toMatch(/[\u202e\u2066]/)
  expect(body.querySelector("input")).toBeNull()
  expect(custom).toBeNull()
  expect(toggle).toBeNull()
  expect(pendingQuestions(new Map([["opaque", card]]))?.answer).toBeUndefined()
  expect(accept.disabled).toBe(true)
  pick.click()
  relabelRequest(card)
  card.requestSubmit()
  expect(respond).not.toHaveBeenCalled()
  accept.click()
  expect(pick.matches(":disabled")).toBe(true)
  pick.dispatchEvent(new Event("change"))
  accept.click()
  expect(respond).toHaveBeenCalledExactlyOnceWith("opaque", "answer", [
    { id: item.id, selected: ["授权 / Authorize"] },
  ])
})

test("计划正文区分真实换行与字面量，纯文本展示不执行标记，无法识别的格式完整保留", () => {
  const prompt = "第一行\n第二行 \\n <b>plain</b>"
  for (const [question, expected] of [
    ["Review\n\n" + JSON.stringify({ task: { prompt } }), prompt],
    ['Review\n\n{"unclosed":', 'Review\n\n{"unclosed":'],
  ]) {
    const { card } = mount({ ...schedule, questions: [{ ...item, question }] })
    expect(card.textContent).toContain(expected)
    expect(card.querySelector("b")).toBeNull()
  }
})

test("仅匹配目的或仅匹配编号仍是普通题，历史补充条件不转成直接授权", () => {
  const draft: QuestionDraft = { sessionId: "s", answers: [] }
  for (const event of [
    { ...schedule, questions: [{ ...item, id: "ordinary" }] },
    { ...schedule, purpose: undefined },
  ]) {
    const { card, toggle, custom, pick } = mount(event, draft)
    expect(card.querySelector(".schedule-question")).toBeNull()
    toggle!.click()
    custom!.value = "仅在有备份时"
    custom!.dispatchEvent(new Event("input"))
    pick.click()
  }
  const { accept, pick, custom } = mount(schedule, draft)
  expect(custom).toBeNull()
  expect(pick.checked).toBe(false)
  expect(accept.disabled).toBe(true)
  expect(respond).not.toHaveBeenCalled()
})

test("收起补充说明后既不能单独启用提交，也不会随选择发送", () => {
  const { custom, toggle, accept, pick } = mount({ ...schedule, purpose: undefined })
  toggle!.click()
  custom!.value = "  说明  "
  custom!.dispatchEvent(new Event("input"))
  expect(accept.disabled).toBe(false)
  toggle!.click()
  expect(accept.disabled).toBe(true)
  pick.click()
  accept.click()
  expect(respond).toHaveBeenCalledExactlyOnceWith("opaque", "answer", [
    { id: item.id, selected: [item.options![0].label] },
  ])
})

test("混合问卷的普通题可自由回答，审批题仍需单独选择，失败后可手动拒绝", async () => {
  const ordinary: Question = { id: "note", question: "备注" }
  const { card, custom, pick, accept } = mount({ ...schedule, questions: [ordinary, item] })
  custom!.value = "  应用范围  "
  custom!.dispatchEvent(new Event("input"))
  expect(accept.disabled).toBe(true)
  pick.click()
  respond.mockRejectedValueOnce(new Error("retry"))
  accept.click()
  await vi.waitFor(() => expect(accept.disabled).toBe(false))
  expect(pick.matches(":disabled")).toBe(false)
  expect(respond).toHaveBeenCalledExactlyOnceWith("opaque", "answer", [
    { id: "note", selected: [], custom: "应用范围" },
    { id: item.id, selected: ["授权 / Authorize"] },
  ])
  card.querySelector<HTMLButtonElement>(".actions button")!.click()
  expect(respond).toHaveBeenLastCalledWith("opaque", "decline", [])
})

test("没有选择也可拒绝回答，失败保留卡片，成功回执前不在本地移除", async () => {
  const { card, accept } = mount()
  const decline = card.querySelector<HTMLButtonElement>(".actions button")!
  expect(accept.disabled).toBe(true)
  expect(decline.textContent).toBe("拒绝回答")
  respond.mockRejectedValueOnce(new Error("retry"))
  decline.click()
  await vi.waitFor(() => expect(decline.disabled).toBe(false))
  expect(accept.disabled).toBe(true)
  expect(card.isConnected).toBe(true)
  decline.click()
  expect(respond).toHaveBeenCalledTimes(2)
  expect(respond).toHaveBeenLastCalledWith("opaque", "decline", [])
  expect(decline.disabled).toBe(true)
  expect(card.isConnected).toBe(true)
})
