// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import { openSubmissions } from "./workshopAuthor"
import type { Entry } from "./workshopModel"

const invoke = vi.hoisted(() => vi.fn())
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => ({ Workshop: invoke }))
vi.mock("../api", () => ({ api: {} }))

const profile = {
  worker: "https://go.chimneys.ai",
  account: "https://github.com",
  accountId: "42",
  login: "Example",
}
const pack: Entry = {
  kind: "theme",
  id: "example",
  title: { zh: "示例", en: "Example" },
  author: "",
  license: "MIT",
  source: "",
  sha256: "local",
  description: "",
  tags: [],
  version: "",
  minApp: "",
  size: 32,
  publishable: true,
  preview: true,
  installed: true,
  active: false,
}
const data = { ...pack, sha256: "b".repeat(64), author: profile.login, version: "1.0.0", minApp: "1.0.0" }
const id = "a".repeat(32)
const plan = { submissionId: id, metadata: data, files: ["theme.json"] }
const item = {
  ...plan,
  status: "approved",
  createdAt: "2026-01-01T00:00:00Z",
  updatedAt: "2026-01-02T00:00:00Z",
}
const listing = {
  entries: [item],
  uploads: true,
  kinds: ["theme"],
  categories: { theme: ["minimal"] },
  licenses: ["MIT"],
  previews: ["theme-preview"],
}
let signal: AbortController
const get = <T extends HTMLElement = HTMLButtonElement>(q: string) => document.querySelector<T>(q)!
const byText = (text: string) => [...document.querySelectorAll("button")].find(b => b.textContent === text)!
const pump = () => vi.advanceTimersByTimeAsync(0)
const count = (name: string) => invoke.mock.calls.filter(([cmd]) => cmd.action === name).length
async function start() {
  openSubmissions([pack, { ...pack, builtin: true, publishable: false }], {}, signal.signal)
  await pump()
}
beforeEach(() => {
  vi.useFakeTimers()
  signal = new AbortController()
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
  invoke.mockReset().mockImplementation(async cmd => {
    switch (cmd.action) {
      case "authorSession":
        return profile
      case "authorList":
        return listing
      case "authorPrepare":
        return plan
      case "authorSubmit":
        return { submission: { ...item, status: "pending" } }
      case "authorDetail":
        return { submission: item }
      case "authorWithdraw":
        return { submission: { ...item, status: "withdrawn" } }
      case "authorRelease":
      case "authorCancel":
        return { ok: true }
    }
    throw new Error("unexpected call")
  })
})
afterEach(() => {
  signal.abort()
  document.body.replaceChildren()
  vi.useRealTimers()
})

it("requires disclosure before login and stops polling when dismissed", async () => {
  invoke
    .mockResolvedValueOnce({ worker: profile.worker, account: profile.account })
    .mockResolvedValueOnce({
      flowId: "test",
      userCode: "ABCD-1234",
      expiresAt: Date.now() + 60000,
      wait: 3000,
    })
    .mockResolvedValueOnce({ wait: 8000 })
  await start()
  expect(invoke).toHaveBeenCalledExactlyOnceWith({ action: "authorSession" })
  expect(document.body.textContent).toContain(profile.account)
  expect(document.body.textContent).toContain(profile.worker)
  byText("同意并登录 GitHub").click()
  await pump()
  expect(invoke).toHaveBeenCalledWith(
    expect.objectContaining({
      action: "authorLogin",
      worker: profile.worker,
      account: profile.account,
      consent: true,
    }),
  )
  expect(document.body.textContent).toContain("ABCD-1234")
  expect(count("authorBrowser")).toBe(0)
  await vi.advanceTimersByTimeAsync(3000)
  expect(count("authorPoll")).toBe(1)
  byText("取消").click()
  await vi.advanceTimersByTimeAsync(8000)
  expect(count("authorPoll")).toBe(1)
  expect(count("authorCancel")).toBe(1)
})

it("only uploads reviewed local packs with explicit rights and a bound account", async () => {
  await start()
  byText("新投稿").click()
  expect(get<HTMLSelectElement>(".ws-publish select").length).toBe(1)
  get(".ws-publish [type=checkbox]").click()
  byText("核对投稿内容").click()
  await pump()
  expect(invoke).toHaveBeenLastCalledWith(
    expect.objectContaining({
      action: "authorPrepare",
      accountId: "42",
      sha256: "local",
      metadata: expect.objectContaining({
        author: "Example",
        previewSource: "theme-preview",
        source: "https://github.com/Example",
      }),
    }),
  )
  expect(document.body.textContent).toContain("theme.json")
  const submit = byText("确认投稿")
  expect(submit.disabled).toBe(true)
  expect(count("authorSubmit")).toBe(0)
  get(".ws-review-plan input").click()
  submit.click()
  submit.click()
  await pump()
  expect(count("authorSubmit")).toBe(1)
  expect(invoke).toHaveBeenLastCalledWith({
    action: "authorSubmit",
    accountId: "42",
    submissionId: id,
    rightsConfirmed: true,
  })
  expect(get("h3").textContent).toBe("待审核")
})

it("refreshes a submission before confirming withdrawal and warns of public scope", async () => {
  await start()
  get(".ws-author-list button").click()
  await pump()
  expect(invoke).toHaveBeenLastCalledWith({ action: "authorDetail", submissionId: id, accountId: "42" })
  byText("撤回投稿").click()
  expect(document.body.textContent).toContain("原因将公开")
  const withdraw = byText("确认撤回")
  expect(withdraw.disabled).toBe(true)
  const reason = get<HTMLInputElement>("[aria-label=撤回原因]")
  reason.value = "Replace design"
  reason.dispatchEvent(new Event("input"))
  withdraw.click()
  await pump()
  expect(invoke).toHaveBeenLastCalledWith({
    action: "authorWithdraw",
    submissionId: id,
    accountId: "42",
    status: "approved",
    updatedAt: item.updatedAt,
    sha256: data.sha256,
    reason: "Replace design",
    confirmed: true,
  })
  expect(get("h3").textContent).toBe("已撤回")
  expect(byText("撤回投稿")).toBeUndefined()
})

it("keeps pending recovery separate from remote withdrawal and does not create a second request", async () => {
  invoke.mockResolvedValueOnce({ ...profile, pending: plan })
  await start()
  expect(byText("新投稿")).toBeUndefined()
  byText("继续投稿").click()
  get(".ws-review-plan input").click()
  invoke.mockRejectedValueOnce(new Error("workshop_result_unknown"))
  byText("核对并继续原投稿").click()
  await pump()
  expect(invoke).toHaveBeenLastCalledWith({
    action: "authorResume",
    accountId: "42",
    submissionId: id,
    rightsConfirmed: true,
  })
  expect(document.body.textContent).toContain("避免重复提交")
  expect(count("authorSubmit")).toBe(0)
  expect(count("authorWithdraw")).toBe(0)
  byText("核对状态").click()
  await pump()
  expect(invoke).toHaveBeenLastCalledWith({ action: "authorDetail", accountId: "42", submissionId: id })
})
