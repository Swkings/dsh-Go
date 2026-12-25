// @vitest-environment jsdom
import { afterEach, beforeAll, beforeEach, expect, it, vi } from "vitest"
import { porch } from "./porch"
import type { ToolContext } from "../shell"

const bridge = vi.hoisted(() => ({ Porch: vi.fn(), Workshop: vi.fn(), OpenCommunityLink: vi.fn() }))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => bridge)
vi.mock("../api", () => ({ api: {} }))
const { Porch, Workshop, OpenCommunityLink } = bridge
const signedOut = { worker: "https://go.chimneys.ai", account: "https://github.com" }
const account = { ...signedOut, accountId: "23", login: "dolphin" }
const state = { fishId: "local", hidden: false, hostingPending: false, outbox: 0, sharePulse: false }
const claim = {
  accountId: "23",
  login: account.login,
  serialNo: 41,
  dna: { theme: "forest_letter" },
  claimedAt: "2025-02-21T08:00:00Z",
  verified: true,
  totalClaimed: 240,
}
const card = { fishName: "彩", ownerAlias: "", fishId: "local", tags: [], publicPersona: "", greetingLine: "" }
const linked = { ...state, card, claimedIsland: claim }
const visible = {
  ...linked,
  card: { ...card, githubLogin: account.login, island: { serialNo: 41, dna: claim.dna } },
}
const claimInput = { fishId: "local", accountId: "23", login: account.login, consent: true }
const flow = { flowId: "private-flow", userCode: "SAMPLE", wait: 1000, expiresAt: 42000 }
let root: HTMLElement
let dispose: ReturnType<typeof porch.mount>
const tick = () => vi.advanceTimersByTimeAsync(0)
const modal = () => document.querySelector<HTMLDialogElement>("dialog[open]")!
const control = (label: string, scope: ParentNode = modal() ?? root) =>
  [...scope.querySelectorAll<HTMLButtonElement>("button:not([hidden])")].find(b => b.textContent === label)!
const click = (text: string) => control(text).click()
const calls = (action: string) => Porch.mock.calls.filter(([key]) => key === action)
async function mount(view: object = state) {
  Porch.mockResolvedValueOnce(view)
  dispose = porch.mount(root, {} as ToolContext)
  await tick()
}
async function manage(session: object = account) {
  Workshop.mockResolvedValueOnce(session)
  root.querySelector<HTMLButtonElement>(".whale-banner button")!.click()
  await tick()
}
async function login() {
  await manage(signedOut)
  click("同意并登录 GitHub")
  expect(modal().textContent).toContain("本机安全存储")
  expect(Workshop.mock.calls).toEqual([[{ action: "authorSession" }]])
  Workshop.mockResolvedValueOnce(flow)
  click("同意并登录 GitHub")
  await tick()
  expect(Workshop).toHaveBeenLastCalledWith({ action: "authorLogin", ...signedOut, consent: true })
  expect(modal().textContent).toContain(flow.userCode)
  expect(document.body.textContent).not.toContain(flow.flowId)
}
beforeAll(() => {
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
})
beforeEach(() => {
  vi.useFakeTimers()
  vi.resetAllMocks()
  root = document.createElement("section")
  document.body.replaceChildren(root)
})
afterEach(() => {
  dispose?.()
  vi.useRealTimers()
  document.body.replaceChildren()
})

it("keeps first view offline and checks only public statistics on demand", async () => {
  await mount()
  expect(Workshop).not.toHaveBeenCalled()
  expect(Porch.mock.calls).toEqual([["state", {}]])
  await manage(signedOut)
  expect(Porch).toHaveBeenCalledOnce()
  expect(OpenCommunityLink).not.toHaveBeenCalled()
  click("去 GitHub 仓库点颗 Star")
  expect(OpenCommunityLink).toHaveBeenCalledWith("https://github.com/ccch1mneyyy/dsh-go")
  Porch.mockResolvedValueOnce({ ...state, totalClaimed: 0 })
  click("查询申领总数")
  await tick()
  expect(modal().textContent).toContain("全球已申领 0 座")
  expect(calls("islandStats")).toEqual([["islandStats", {}]])
  expect(calls("islandClaim")).toHaveLength(0)
})

it("starts device authorization only after review, cancels scheduled polling on exit", async () => {
  await mount()
  await login()
  click("打开 GitHub 授权页")
  await tick()
  expect(Workshop).toHaveBeenLastCalledWith({ action: "authorBrowser" })
  dispose?.()
  await vi.advanceTimersByTimeAsync(6000)
  expect(Workshop).toHaveBeenLastCalledWith({ action: "authorCancel", flowId: flow.flowId })
  expect(Workshop.mock.calls.some(([v]) => v.action === "authorPoll")).toBe(false)
  expect(calls("islandClaim")).toHaveLength(0)
})

it("reads the signed-in identity after authorization without claiming or sharing, and confirms sign out", async () => {
  await mount()
  await login()
  Workshop.mockResolvedValueOnce({ wait: 1400 }).mockResolvedValueOnce({ ok: true }).mockResolvedValueOnce(account)
  await vi.advanceTimersByTimeAsync(2400)
  expect(Workshop).toHaveBeenLastCalledWith({ action: "authorSession" })
  expect(modal().textContent).toContain("@dolphin")
  expect(modal().textContent).not.toContain(flow.userCode)
  expect(Porch).toHaveBeenCalledOnce()
  click("退出登录")
  expect(modal().textContent).toContain("创意工坊")
  Workshop.mockResolvedValueOnce({ ok: true }).mockResolvedValueOnce(signedOut)
  click("退出登录")
  await tick()
  expect(Workshop).toHaveBeenCalledWith({ action: "authorLogout", accountId: "23" })
  expect(modal().textContent).not.toContain("@dolphin")
  expect(Porch).toHaveBeenCalledOnce()
})

it("requires separate scope review, binds the account and local identity and reads back the saved claim", async () => {
  await mount()
  await manage()
  click("申领鲸屿")
  expect(modal().textContent).toContain("go.chimneys.ai")
  expect(modal().textContent).toContain("本机门廊 ID")
  expect(modal().textContent).toContain("不会自动更改")
  expect(calls("islandClaim")).toHaveLength(0)
  const verify = control("核验并申领")
  const fresh = { ...state, claimedIsland: claim }
  Porch.mockResolvedValueOnce(fresh).mockResolvedValueOnce(fresh)
  verify.click()
  verify.click()
  await tick()
  expect(Porch.mock.calls).toEqual([
    ["state", {}],
    ["islandClaim", claimInput],
    ["state", {}],
  ])
  expect(root.textContent).toContain("第 00041 号鲸屿")
  expect(root.textContent).toContain("已通过签名核验")
  expect(modal().textContent).toContain("名片不含鲸屿身份")
})

it("requires signed proof and discloses all identity data before publishing, independently of local claim", async () => {
  await mount(linked)
  click("编辑")
  const include = modal().querySelector<HTMLInputElement>(".whale-choice input")!
  expect(include.checked).toBe(false)
  include.click()
  click("核对内容")
  expect(modal().textContent).toContain("哈希和签名证明")
  expect(modal().textContent).toContain("GitHub 数字 ID")
  expect(modal().textContent).toContain("@dolphin")
  expect(calls("publish")).toHaveLength(0)
  click("返回")
  expect(modal().querySelector<HTMLInputElement>(".whale-choice input")!.checked).toBe(true)
  click("核对内容")
  Porch.mockResolvedValueOnce(visible).mockResolvedValueOnce(visible)
  click("确认发布")
  await tick()
  expect(calls("publish")).toEqual([["publish", { card, ...claimInput, on: true }]])
  expect(root.textContent).toContain("已随名片公开")
  expect(Porch).toHaveBeenLastCalledWith("state", {})
})

it("keeps unsigned claims private and never exposes an unrelated account without fresh consent", async () => {
  await mount({ ...linked, claimedIsland: { ...claim, verified: false } })
  expect(root.textContent).toContain("仅本机可见")
  click("编辑")
  expect(modal().querySelector(".whale-choice")).toBeNull()
  modal().close()
  await manage({ ...account, accountId: "44", login: "other" })
  click("申领鲸屿")
  expect(modal().textContent).toContain("新账号的鲸屿")
  Porch.mockRejectedValueOnce(new Error("social/stale")).mockResolvedValueOnce(linked)
  click("核验并申领")
  await tick()
  expect(calls("islandClaim")).toHaveLength(1)
  expect(modal()).toBeNull()
  expect(root.textContent).toContain("已重新读取")
  expect(calls("publish")).toHaveLength(0)
})

it("can withdraw without GitHub sign-in, keeps the local claim, and distinguishes pending remote changes", async () => {
  await mount(visible)
  await manage(signedOut)
  click("从名片撤下身份")
  expect(modal().textContent).toContain("副本无法收回")
  expect(calls("islandUnpublish")).toHaveLength(0)
  const saved = { ...linked, hostingPending: true }
  Porch.mockResolvedValueOnce({ ...saved, issue: "social/offline" }).mockResolvedValueOnce(saved)
  click("从名片撤下身份")
  await tick()
  expect(calls("islandUnpublish")).toEqual([["islandUnpublish", { fishId: "local" }]])
  expect(root.textContent).toContain("名片状态尚未同步")
  expect(root.textContent).toContain("连不上海面")
  expect(root.textContent).toContain("第 00041 号鲸屿")
  expect(root.textContent).not.toContain("已随名片公开")
  expect(Workshop).toHaveBeenCalledOnce()
})

it("never treats a lost readback as success and refreshes without repeating a claim", async () => {
  await mount()
  await manage()
  click("申领鲸屿")
  Porch.mockResolvedValueOnce(linked).mockRejectedValueOnce(new Error("private-answer"))
  click("核验并申领")
  await tick()
  expect(root.textContent).toContain("未能核对更改")
  expect(root.textContent).not.toContain("private-answer")
  expect(root.textContent).not.toContain("第 00041 号鲸屿")
  Porch.mockResolvedValueOnce(linked)
  click("刷新")
  await tick()
  expect(calls("islandClaim")).toHaveLength(1)
  expect(root.textContent).toContain("第 00041 号鲸屿")
})

it("separates hidden hosting from the network proof request, including disclosure before going visible", async () => {
  await mount({ ...linked, hidden: true })
  click("编辑")
  modal().querySelector<HTMLInputElement>(".whale-choice input")!.click()
  click("核对内容")
  expect(modal().textContent).toContain("go.chimneys.ai")
  expect(modal().textContent).toContain("解除后随名片公开")
  expect(modal().textContent).not.toContain("只保存到本机")
  const hidden = { ...visible, hidden: true }
  Porch.mockResolvedValueOnce(hidden).mockResolvedValueOnce(hidden)
  click("保存到本机")
  await tick()
  expect(calls("publish")).toEqual([["publish", { card, ...claimInput, on: true }]])
  expect(root.textContent).not.toContain("已随名片公开")
  root.querySelector<HTMLButtonElement>('[aria-label="深潜隐身 · 停用"]')!.click()
  expect(modal().textContent).toContain("GitHub 数字 ID")
  expect(calls("hidden")).toHaveLength(0)
})
