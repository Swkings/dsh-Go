// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import { showPullRequest } from "./pullRequest"
import { files } from "./workspaceFiles"
import type { ToolContext } from "../shell"

const bridge = vi.hoisted(() => ({
  ReadPullRequest: vi.fn(),
  PullAccount: vi.fn(),
  OpenCommunityLink: vi.fn(),
  Workshop: vi.fn(),
  Tool: vi.fn(),
  PreviewImage: vi.fn(),
  DownloadFile: vi.fn(),
}))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => bridge)
vi.mock("../api", () => ({
  api: { sessions: async () => [{ sessionId: "first" }, { sessionId: "second" }] },
  subscribe: () => vi.fn(),
}))

const preview = { repo: "octo/demo", branch: "feature", scope: "current", login: "", canLogin: true }
const pull = {
  repo: "base/demo",
  number: 42,
  title: "Fix <img src=bad>",
  state: "open",
  head: "feature",
  base: "main",
  review: "changes",
  merge: "conflicts",
  truncated: true,
  checks: [
    { name: "lint", outcome: "failed", url: "https://ci.example/run/3" },
    { name: "build", outcome: "passed" },
    { name: "docs", outcome: "skipped" },
    { name: "other", outcome: "running" },
  ],
}
const answer = { ...preview, result: { pull } }
let page: AbortController
function click(label: string) {
  const button = [...document.querySelectorAll("button")].find(el => el.textContent === label)
  expect(button, label).toBeDefined()
  button!.click()
}
function tick(time = 0) {
  return vi.advanceTimersByTimeAsync(time)
}
function text() {
  return document.querySelector("dialog")?.textContent ?? ""
}

beforeEach(() => {
  vi.useFakeTimers()
  page = new AbortController()
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
})
afterEach(() => {
  page.abort()
  document.body.replaceChildren()
  vi.useRealTimers()
  vi.resetAllMocks()
})

it("previews the workspace before GitHub, counts non-skipped checks and opens links only on click", async () => {
  bridge.ReadPullRequest.mockResolvedValueOnce(preview).mockResolvedValueOnce(answer)
  showPullRequest("first", page.signal)
  await tick()
  expect(bridge.ReadPullRequest).toHaveBeenCalledExactlyOnceWith("first", "")
  expect(text()).toContain("octo/demo")
  expect(text()).toContain("api.github.com")
  click("查询 GitHub")
  await tick()
  expect(bridge.ReadPullRequest).toHaveBeenLastCalledWith("first", "current")
  for (const part of [
    "base/demo #42",
    "feature → main",
    "要求修改",
    "有冲突，要先解决",
    "CI 1/3",
    "其余 1 项",
    "只列出了前 100 项",
  ])
    expect(text()).toContain(part)
  expect(document.querySelector("img")).toBeNull()
  expect(bridge.OpenCommunityLink).not.toHaveBeenCalled()
  click("ci.example")
  expect(bridge.OpenCommunityLink).toHaveBeenCalledWith("https://ci.example/run/3")
  click("在 GitHub 打开")
  expect(bridge.OpenCommunityLink).toHaveBeenCalledWith("https://github.com/base/demo/pull/42")
  page.abort()
  await tick(600000)
  expect(bridge.ReadPullRequest).toHaveBeenCalledTimes(2)
})

it("honors the reset time, retains transient results and drops them on a branch change", async () => {
  const reset = Date.now() + 600000
  bridge.ReadPullRequest.mockResolvedValueOnce(preview)
    .mockResolvedValueOnce(answer)
    .mockResolvedValueOnce({ ...preview, result: { failure: "rate-limited", retryAt: reset } })
    .mockResolvedValueOnce({ ...preview, scope: "next", branch: "new" })
  showPullRequest("first", page.signal)
  await tick()
  click("查询 GitHub")
  await tick(300000)
  expect(text()).toContain("GitHub 限流")
  expect(text()).toContain("上次查询结果")
  expect(text()).toContain("#42")
  await tick(300000)
  expect(bridge.ReadPullRequest).toHaveBeenCalledTimes(3)
  await tick(5000)
  expect(text()).toContain("new")
  expect(text()).not.toContain("#42")
  expect(text()).toContain("查询 GitHub")
  await tick(600000)
  expect(bridge.ReadPullRequest).toHaveBeenCalledTimes(4)
})

it("cancels a pending file session lookup on selection change and ignores its late reply", async () => {
  let resolve!: (value: unknown) => void
  const pending = Object.assign(
    new Promise(done => {
      resolve = done
    }),
    { cancel: vi.fn() },
  )
  bridge.ReadPullRequest.mockReturnValueOnce(pending)
  const root = document.createElement("div")
  document.body.append(root)
  const dispose = files.mount(root, {} as ToolContext)
  await tick()
  const picker = root.querySelector("select")!
  picker.value = "first"
  picker.dispatchEvent(new Event("change"))
  click("GitHub PR")
  expect(bridge.ReadPullRequest).toHaveBeenCalledWith("first", "")
  picker.value = "second"
  picker.dispatchEvent(new Event("change"))
  expect(pending.cancel).toHaveBeenCalledOnce()
  resolve(answer)
  await tick()
  expect(document.querySelector("dialog")).toBeNull()
  if (dispose) dispose()
})

it("separates PR device consent, cancellation, sign-in and sign-out from the Workshop account", async () => {
  bridge.ReadPullRequest.mockResolvedValueOnce(preview)
    .mockResolvedValueOnce(preview)
    .mockResolvedValueOnce({ ...preview, login: "reader", scope: "private" })
    .mockResolvedValueOnce(preview)
  const code = { userCode: "CODE-1234", flowId: "query", wait: 1000, expiresAt: Date.now() + 60000 }
  bridge.PullAccount.mockResolvedValueOnce(code)
    .mockResolvedValueOnce({ ok: true })
    .mockResolvedValueOnce(code)
    .mockResolvedValueOnce({ ok: true })
    .mockResolvedValueOnce({ ok: true })
  showPullRequest("first", page.signal)
  await tick()
  expect(text()).toContain("repo 授权包含写入权限")
  expect(bridge.PullAccount).not.toHaveBeenCalled()
  click("同意并登录 GitHub")
  await tick()
  expect(text()).toContain("CODE-1234")
  expect(bridge.PullAccount).toHaveBeenCalledWith("login", "", true)
  click("取消")
  await tick(5000)
  expect(bridge.PullAccount).toHaveBeenLastCalledWith("cancel", "query", false)
  showPullRequest("first", page.signal)
  await tick()
  click("同意并登录 GitHub")
  await tick(1000)
  expect(bridge.PullAccount).toHaveBeenLastCalledWith("poll", "query", false)
  expect(text()).toContain("@reader")
  click("退出登录")
  await tick()
  expect(bridge.PullAccount).toHaveBeenLastCalledWith("logout", "reader", false)
  expect(text()).not.toContain("@reader")
  expect(bridge.Workshop).not.toHaveBeenCalled()
})
