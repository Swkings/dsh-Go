// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import { cardDrafts } from "./tavernCardDraft"

const api = vi.hoisted(() => ({
  TavernCardDrafts: vi.fn(),
  TavernOpenCardDraft: vi.fn(),
  TavernSaveCardDraft: vi.fn(),
  TavernRebaseCardDraft: vi.fn(),
  TavernApplyCardDraft: vi.fn(),
  TavernDeleteCardDraft: vi.fn(),
  TavernShelf: vi.fn(),
  TavernUpdateCard: vi.fn(),
}))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => api)
vi.mock("../api", () => ({ api: {} }))
const base = { id: "card", name: "A", description: "old" }
const proposed = { ...base, name: "B", description: "new" }
const draft = {
  base,
  proposed,
  source: "source",
  changes: ["name", "description"],
  id: "draft",
  revision: 1,
  updatedAt: 42,
}
const refresh = vi.fn()
let view: HTMLDialogElement
function button(label: string) {
  return [...view.querySelectorAll("button")].find(item => item.textContent === label)
}
async function press(label: string) {
  await vi.waitFor(() => expect(button(label)?.matches(":enabled")).toBe(true))
  button(label)!.click()
}
beforeEach(() => {
  vi.resetAllMocks()
  document.body.innerHTML = '<div id="notice"></div><dialog></dialog>'
  view = document.querySelector("dialog")!
  view.showModal = () => {
    view.open = true
  }
  view.close = () => {
    view.open = false
  }
  api.TavernCardDrafts.mockResolvedValue([{ id: "draft", revision: 1, name: "B", updatedAt: 42 }])
  api.TavernOpenCardDraft.mockResolvedValue(draft)
})
afterEach(() => document.body.replaceChildren())

it("reviews a new draft independently, confirms the checked fields and retries only the shelf read", async () => {
  api.TavernOpenCardDraft.mockResolvedValueOnce({ ...draft, id: "", revision: 0, proposed: base, changes: [] })
  api.TavernSaveCardDraft.mockResolvedValue(draft)
  const other = { ...base, id: "copy", name: "B" }
  api.TavernApplyCardDraft.mockResolvedValue(other)
  api.TavernShelf.mockResolvedValueOnce([{ card: base }]).mockResolvedValue([{ card: base }, { card: other }])
  cardDrafts(view, "card", refresh)
  await press("新建角色草稿")
  await vi.waitFor(() => expect(view.querySelector(".tavern-editor")).toBeTruthy())
  view.querySelector<HTMLInputElement>('input[aria-label="角色名称"]')!.value = "B"
  view.querySelector<HTMLTextAreaElement>('textarea[aria-label="角色设定"]')!.value = "new"
  await press("保存草稿并核对")
  await vi.waitFor(() => expect(view.querySelectorAll("input[type=checkbox]")).toHaveLength(2))
  expect(api.TavernSaveCardDraft).toHaveBeenCalledWith("", 0, "source", expect.objectContaining(proposed))
  expect(api.TavernUpdateCard).not.toHaveBeenCalled()
  expect(view.textContent).toContain("old")
  expect(view.textContent).toContain("new")
  view.querySelectorAll<HTMLInputElement>("input[type=checkbox]")[1].click()
  await press("另存为新角色")
  expect(api.TavernApplyCardDraft).not.toHaveBeenCalled()
  await press("取消")
  expect(view.querySelectorAll<HTMLInputElement>("input[type=checkbox]")[1].checked).toBe(false)
  await press("另存为新角色")
  await press("另存为新角色")
  await vi.waitFor(() => expect(api.TavernShelf).toHaveBeenCalledOnce())
  expect(api.TavernApplyCardDraft).toHaveBeenCalledWith("card", "draft", 1, ["name"], true)
  expect(view.open).toBe(true)
  expect(refresh).not.toHaveBeenCalled()
  await press("刷新")
  await vi.waitFor(() => expect(view.open).toBe(false))
  expect(api.TavernApplyCardDraft).toHaveBeenCalledOnce()
  expect(refresh).toHaveBeenCalledWith([{ card: base }, { card: other }])
})

it("requires a fresh review of the current source and reports stale deletion without hiding it", async () => {
  api.TavernOpenCardDraft.mockResolvedValue({
    ...draft,
    current: { ...base, scenario: "elsewhere" },
    currentSource: "new-source",
  })
  api.TavernRebaseCardDraft.mockResolvedValue({ ...draft, revision: 2 })
  api.TavernDeleteCardDraft.mockRejectedValue(new Error("tavern/card-draft-stale"))
  cardDrafts(view, "card", refresh)
  await press("B")
  await vi.waitFor(() => expect(view.textContent).toContain("elsewhere"))
  expect(button("应用到原卡")).toBeUndefined()
  await press("按当前角色卡继续")
  await vi.waitFor(() => expect(button("应用到原卡")).toBeTruthy())
  expect(api.TavernRebaseCardDraft).toHaveBeenCalledWith("card", "draft", 1, "new-source")
  expect(api.TavernApplyCardDraft).not.toHaveBeenCalled()
  await press("删除")
  expect(api.TavernDeleteCardDraft).not.toHaveBeenCalled()
  await press("确认删除")
  await vi.waitFor(() => expect(view.textContent).toContain("草稿或原卡已变更"))
  expect(api.TavernDeleteCardDraft).toHaveBeenCalledWith("card", "draft", 2)
  expect(view.open).toBe(true)
})

it("does not act on a retired editor", async () => {
  cardDrafts(view, "card", refresh)
  await press("B")
  await press("继续编辑")
  view.close()
  button("保存草稿并核对")!.click()
  expect(api.TavernSaveCardDraft).not.toHaveBeenCalled()
})
