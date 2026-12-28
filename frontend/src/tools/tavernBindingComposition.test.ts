// @vitest-environment jsdom
import { expect, it, vi } from "vitest"
import { bindingComposition } from "./tavernBindingComposition"

vi.mock("../api", () => ({ api: {} }))

const group = {
  bindingId: "member",
  scope: "character",
  name: "<b>Lookout</b>",
  worldInfo: true,
  regex: false,
  definition: false,
  cast: 0,
  references: 0,
  resolved: 0,
  issues: null,
}
const proposal = { rows: [group], eventReferencesEligible: true, stateReferencesEligible: true }

it("warns about active book collisions and shows state review counts without claiming execution", () => {
  const [panel] = bindingComposition({
    ...proposal,
    bookConflict: true,
    state: { rules: 2, replacements: 1, issues: ["schema_parent"] },
  })
  expect(panel.textContent).toContain("玩法包和已有世界书的标识冲突")
  expect(panel.textContent).toContain("已识别状态规则 2 条 · 被替换的字段 1 个")
  expect(panel.textContent).toContain("schema_parent")
})

it("distinguishes local effect eligibility from reference checks and actual execution", () => {
  const [panel] = bindingComposition({
    ...proposal,
    events: { handlers: 0, issues: ["card_event_guard", "card_event_action"] },
  })
  expect(panel.textContent).toContain("可用的本地通知与解锁处理器 · 0")
  expect(panel.textContent).toContain("card_event_guard · card_event_action")
  expect(panel.textContent).not.toContain("事件规则中的事件引用无效")
  expect(panel.textContent).toContain("不会执行包内动作")
})

it("shows the host view without interpreting pack markup or listing roles from another scope", () => {
  expect(bindingComposition()).toEqual([])
  expect(bindingComposition({ ...proposal, rows: [] })).toEqual([])
  const [preview] = bindingComposition({
    ...proposal,
    rows: [
      group,
      {
        ...group,
        scope: "chat",
        name: "Ship",
        bindingId: "room",
        regex: true,
        definition: true,
        cast: 1,
        references: 2,
        resolved: 1,
        issues: ["unresolved_reference"],
      },
    ],
  })
  const [member, chat] = preview.querySelectorAll("article")
  expect(member.textContent).toContain("<b>Lookout</b>")
  expect(member.querySelector("b")).toBeNull()
  expect(member.textContent).toContain("世界书")
  expect(member.textContent).not.toMatch(/正则规则|玩法声明/)
  expect(chat.textContent).toContain("对话玩法包")
  expect(chat.textContent).toContain("已解析引用 1/2 · 已确认角色 1")
  expect(chat.textContent).toContain("unresolved_reference")
})

it("reports invalid event targets only for the affected declaration domain", () => {
  const [state] = bindingComposition({ ...proposal, stateReferencesEligible: false })
  expect(state.textContent).toContain("状态规则中的事件引用")
  expect(state.textContent).not.toContain("事件规则中的事件引用")
  const [event] = bindingComposition({ ...proposal, eventReferencesEligible: false })
  expect(event.textContent).toContain("事件规则中的事件引用")
  expect(event.textContent).not.toContain("状态规则中的事件引用")
})
