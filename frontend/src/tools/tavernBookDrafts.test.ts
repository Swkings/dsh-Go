// @vitest-environment jsdom
import { beforeEach, expect, it, vi } from "vitest"
import { bookDrafts } from "./tavernBookDrafts"

const service = vi.hoisted(() => ({
  TavernBookAuthorDrafts: vi.fn(),
  TavernSaveAuthorBook: vi.fn(),
}))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)
vi.mock("../api", () => ({ api: {} }))

const book = { id: "private-book", name: "<i>Harbour</i> password=fixtureHidden", entries: 7 }
const draft = { id: "private-draft", revision: 8, changes: 3, updatedAt: 2000, books: [book] }
const refreshed = vi.fn()
let dialog: HTMLDialogElement
let panel: HTMLDetailsElement

function click(label: string) {
  const b = [...panel.querySelectorAll("button")].find(b => b.textContent === label)!
  b.click()
}

beforeEach(() => {
  vi.resetAllMocks()
  dialog = document.createElement("dialog")
  dialog.open = true
  panel = bookDrafts(dialog, refreshed)
  dialog.append(panel)
  document.body.replaceChildren(dialog)
})

it("展开后才请求，选择同名书和修订时只提交确认过的来源，成功后刷新书目", async () => {
  service.TavernBookAuthorDrafts.mockResolvedValue([
    draft,
    { ...draft, id: "private-revision", books: [book, { ...book, id: "private-second" }] },
  ])
  let finish!: (result: unknown) => void
  service.TavernSaveAuthorBook.mockReturnValueOnce(new Promise(resolve => (finish = resolve)))
  expect(service.TavernBookAuthorDrafts).not.toHaveBeenCalled()
  panel.open = true
  await vi.waitFor(() => expect(panel.querySelectorAll("select")).toHaveLength(2))
  const [source, books] = panel.querySelectorAll("select")
  source.selectedIndex = 1
  source.dispatchEvent(new Event("change"))
  expect(source.options[1].text).toContain("旧稿 2 · 修订 8")
  expect(books.options[1].text).toContain("世界书 2 · 7 条")
  expect(panel.innerHTML).not.toMatch(/private-|fixtureHidden|<i>/)
  books.selectedIndex = 1
  books.dispatchEvent(new Event("change"))
  click("另存为新书")
  expect(source.disabled && books.disabled).toBe(true)
  click("取消")
  expect(service.TavernSaveAuthorBook).not.toHaveBeenCalled()
  click("另存为新书")
  click("确认另存")
  click("确认另存")
  expect(service.TavernSaveAuthorBook).toHaveBeenCalledExactlyOnceWith(
    "private-revision",
    8,
    "private-second",
  )
  finish({ ...book, id: "private-copy", active: false })
  await vi.waitFor(() => expect(refreshed).toHaveBeenCalledExactlyOnceWith("private-copy"))
  expect(panel.textContent).toContain("已另存为未启用的新书，共 7 条。")
  expect(panel.innerHTML).not.toMatch(/private-|fixtureHidden|<i>/)
})

it("仅显示稳定错误，允许重新加载，关闭后不刷新旧页面", async () => {
  service.TavernBookAuthorDrafts.mockRejectedValueOnce(new Error("unsafe-message")).mockResolvedValue([draft])
  panel.open = true
  await vi.waitFor(() => expect(panel.textContent).toContain("重试"))
  expect(panel.textContent).not.toContain("unsafe-message")
  click("重试")
  await vi.waitFor(() => expect(panel.querySelectorAll("select")).toHaveLength(2))
  service.TavernSaveAuthorBook.mockRejectedValueOnce(new Error("tavern/pack-draft-stale"))
  click("另存为新书")
  click("确认另存")
  await vi.waitFor(() => expect(panel.textContent).toContain("来源或选项已更改"))
  expect(refreshed).not.toHaveBeenCalled()
  service.TavernSaveAuthorBook.mockResolvedValueOnce(book)
  click("另存为新书")
  click("确认另存")
  dialog.open = false
  await Promise.resolve()
  expect(refreshed).not.toHaveBeenCalled()
})

it("没有书稿时没有写入按钮", async () => {
  service.TavernBookAuthorDrafts.mockResolvedValue([])
  panel.open = true
  await vi.waitFor(() => expect(panel.textContent).toContain("没有可另存的世界书草稿。"))
  expect(panel.querySelector("button")).toBeNull()
})
