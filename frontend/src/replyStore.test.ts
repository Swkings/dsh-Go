// @vitest-environment jsdom
import { beforeEach, expect, it, vi } from "vitest"
import { ReplyStore } from "./replyStore"

const api = vi.hoisted(() => ({
  promptConnection: vi.fn(),
  replyVersions: vi.fn(),
  onReplyVersions: vi.fn(),
}))
vi.mock("./api", () => ({ api }))

const forks = [{ parentSessionId: "a", parentPromptSeq: 5, childSessionId: "b", childPromptSeq: 7 }]
let changed: (connection: string) => void
let store: ReplyStore

beforeEach(() => {
  vi.resetAllMocks()
  document.body.innerHTML = '<div id="notice"></div>'
  api.promptConnection.mockResolvedValue("first")
  api.onReplyVersions.mockImplementation(callback => (changed = callback))
  store = new ReplyStore(vi.fn())
})

it("主机切换后不接受旧快照或旧连接的更新事件", async () => {
  let release!: (value: unknown) => void
  api.replyVersions
    .mockReturnValueOnce(new Promise(resolve => (release = resolve)))
    .mockResolvedValue({ forks: [] })
  store.reset(true)
  await vi.waitFor(() => expect(api.replyVersions).toHaveBeenCalledWith("first"))
  api.promptConnection.mockResolvedValue("second")
  store.reset(true)
  await vi.waitFor(() => expect(api.replyVersions).toHaveBeenCalledWith("second"))
  release({ forks, unsaved: true })
  changed("first")
  await Promise.resolve()
  expect(api.replyVersions).toHaveBeenCalledTimes(2)
  expect(store.index.selectionFor("a", 5)).toBeUndefined()
  expect(document.body.textContent).toBe("")
})

it("晚到的待发送记录不会替换刚确认的版本，存储失败仍可在本次连接切换", async () => {
  let release!: (value: unknown) => void
  api.replyVersions
    .mockReturnValueOnce(new Promise(resolve => (release = resolve)))
    .mockResolvedValue({ forks, unsaved: true })
  store.reset(true)
  await vi.waitFor(() => expect(api.replyVersions).toHaveBeenCalledOnce())
  changed("first")
  await vi.waitFor(() => expect(store.index.selectionFor("b", 7)?.index).toBe(1))
  release({ forks: [{ ...forks[0], childPromptSeq: null }] })
  await Promise.resolve()
  expect(store.index.needsPrompt("b")).toBe(false)
  expect(document.body.textContent).toContain("回答版本关系未保存")
  store.reset(false)
  expect(store.index.selectionFor("a", 5)).toBeUndefined()
})
