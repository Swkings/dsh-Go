// @vitest-environment jsdom
import { afterEach, beforeAll, expect, test, vi } from "vitest"
import type { ToolContext } from "../shell"
import { cloudAccount } from "./cloudAccount"

const service = vi.hoisted(() => ({
  CloudState: vi.fn(),
  CloudLogin: vi.fn(),
  CloudProviders: vi.fn(),
  CloudStartQR: vi.fn(),
  CloudAwaitQR: vi.fn(),
  CloudHosts: vi.fn(),
  CloudLogout: vi.fn(),
  CloudForgetHost: vi.fn(),
  CloudRemoveHost: vi.fn(),
}))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)
vi.mock("../api", () => ({ api: {} }))
vi.mock("qrcode", () => ({ default: { toCanvas: async () => document.createElement("canvas") } }))
beforeAll(() => {
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.dispatchEvent(new Event("close"))
  }
})
afterEach(() => {
  document.body.replaceChildren()
  vi.clearAllMocks()
})
const signed = {
  user: { deviceId: "phone", account: "A", deviceName: "Desk", server: "https://server.test" },
}
const loggedOut = { user: { deviceId: "", server: "https://server.test" } }
const host = {
  id: "host",
  platform: "linux",
  online: true,
  name: "Office",
  fingerprint: "B00B99FF8877",
  trust: "unpinned",
}
function open() {
  const root = document.createElement("section")
  const notice = document.createElement("div")
  notice.id = "notice"
  document.body.append(root, notice)
  const ctx = { connectCloud: vi.fn(), cloudDisconnected: vi.fn(), notify: vi.fn() }
  const cancel = cloudAccount.mount(root, ctx as unknown as ToolContext)
  return {
    ...ctx,
    root,
    cancel: () => {
      if (cancel) cancel()
    },
  }
}
function click(label: string) {
  const b = [...document.querySelectorAll("button")].find(node => node.textContent === label)
  if (!b) throw new Error("missing button " + label)
  b.click()
}

test("switching the server clears the password, and first use asks for an explicit fingerprint confirmation", async () => {
  service.CloudState.mockResolvedValueOnce(loggedOut).mockResolvedValue(signed)
  service.CloudLogin.mockResolvedValue(undefined)
  service.CloudHosts.mockResolvedValue([host])
  const page = open()
  await vi.waitFor(() => expect(page.root.textContent).toContain("登录客户端"))
  const password = page.root.querySelector<HTMLInputElement>('input[type="password"]')!
  password.value = crypto.randomUUID()
  const server = page.root.querySelector<HTMLInputElement>('input[type="url"]')!
  server.dispatchEvent(new Event("input"))
  expect(password.value).toEqual("")
  page.root.querySelector<HTMLInputElement>('input[type="email"]')!.value = "u@example.test"
  password.value = crypto.randomUUID()
  click("登录")
  await vi.waitFor(() => expect(page.root.textContent).toContain("Office"))
  expect(password.value).toEqual("")
  click("连接")
  expect(document.querySelector("dialog")?.textContent).toContain("B00B 99FF 8877")
  expect(page.connectCloud).not.toHaveBeenCalled()
  click("信任并连接")
  expect(page.connectCloud).toHaveBeenCalledWith(host.id, host.fingerprint)
  page.cancel()
})

test("changed keys cannot connect, and an unrelated local connection survives cloud logout", async () => {
  service.CloudState.mockResolvedValueOnce(signed).mockResolvedValue(loggedOut)
  service.CloudHosts.mockResolvedValue([{ ...host, trust: "keyChanged", pinned: "ABCDABCDABCD" }])
  service.CloudLogout.mockResolvedValue({ disconnected: false, revoked: false })
  const page = open()
  await vi.waitFor(() => expect(page.root.textContent).toContain("原指纹 ABCD ABCD ABCD"))
  expect([...page.root.querySelectorAll("button")].some(node => node.textContent === "连接")).toBe(false)
  click("退出登录")
  click("确定")
  await vi.waitFor(() => expect(page.root.textContent).toContain("登录客户端"))
  expect(page.notify).toHaveBeenCalled()
  expect(page.cloudDisconnected).not.toHaveBeenCalled()
  page.cancel()
})

test("membership revocation waits for server confirmation before clearing the active cloud session", async () => {
  service.CloudState.mockResolvedValue({ ...signed, connected: "host" })
  service.CloudHosts.mockResolvedValue([{ ...host, trust: "pinned", pinned: host.fingerprint }])
  service.CloudRemoveHost.mockRejectedValueOnce(new Error("MEMBERSHIP_REQUIRED")).mockResolvedValueOnce(true)
  const page = open()
  await vi.waitFor(() => expect(page.root.textContent).toContain("当前连接"))
  click("解除关联")
  click("确定")
  await vi.waitFor(() => expect(document.querySelector("dialog")?.textContent).toContain("MEMBERSHIP_REQUIRED"))
  expect(page.cloudDisconnected).not.toHaveBeenCalled()
  expect(page.root.textContent).toContain("Office")
  click("确定")
  await vi.waitFor(() => expect(page.cloudDisconnected).toHaveBeenCalledOnce())
  expect(service.CloudRemoveHost).toHaveBeenCalledWith("phone", "host")
  page.cancel()
})

test("forgetting a disconnected host still warns before losing its drafts", async () => {
  service.CloudState.mockResolvedValue({ ...signed, retainedHost: host.id })
  service.CloudHosts.mockResolvedValue([{ ...host, trust: "pinned", pinned: host.fingerprint }])
  const page = open()
  await vi.waitFor(() => expect(page.root.textContent).toContain("连接已断开"))
  click("忘记指纹")
  expect(document.querySelector("dialog")?.textContent).toContain("未发送的草稿会被清除")
  click("取消")
  expect(service.CloudForgetHost).not.toHaveBeenCalled()
  click("退出登录")
  expect(document.querySelector("dialog")?.textContent).toContain("未发送的草稿会被清除")
  page.cancel()
})

test("leaving while authorizing cancels the pending QR poll and removes the QR canvas", async () => {
  service.CloudState.mockResolvedValue(loggedOut)
  service.CloudProviders.mockResolvedValue([{ id: "example", displayName: "Example sign-in" }])
  service.CloudStartQR.mockResolvedValue({
    id: "handle",
    url: "https://server.test/login",
    expiresAt: Date.now() + 5000,
  })
  let reject!: () => void
  const pending = new Promise<void>((_, fail) => {
    reject = fail
  })
  const cancel = vi.fn(() => reject())
  service.CloudAwaitQR.mockReturnValue(Object.assign(pending, { cancel }))
  const page = open()
  await vi.waitFor(() => expect(page.root.textContent).toContain("查询扫码方式"))
  click("查询扫码方式")
  await vi.waitFor(() => expect(page.root.textContent).toContain("Example sign-in"))
  click("Example sign-in")
  await vi.waitFor(() => expect(document.querySelector("dialog canvas")).toBeTruthy())
  page.cancel()
  expect(cancel).toHaveBeenCalledOnce()
  expect(document.querySelector("dialog")).toBeNull()
})

test("a rejected refresh cannot switch accounts silently while the previous device still has an active tunnel", async () => {
  service.CloudState.mockResolvedValueOnce({ ...signed, connected: "host" })
    .mockResolvedValueOnce({ ...loggedOut, connected: "host" })
    .mockResolvedValue(loggedOut)
  service.CloudHosts.mockRejectedValueOnce(new Error("ACCOUNT_AUTH_REQUIRED"))
  service.CloudLogout.mockResolvedValue({ disconnected: true, revoked: false })
  const page = open()
  await vi.waitFor(() => expect(page.root.textContent).toContain("断开旧连接"))
  expect(page.root.querySelector("input[type=password]")).toBeNull()
  expect(page.cloudDisconnected).not.toHaveBeenCalled()
  click("断开旧连接")
  click("确定")
  await vi.waitFor(() => expect(page.root.textContent).toContain("登录客户端"))
  expect(service.CloudLogout).toHaveBeenCalledWith("")
  expect(page.cloudDisconnected).toHaveBeenCalledOnce()
  page.cancel()
})

test("a changed descriptor between listing and dialing refreshes trust without closing the previous host", async () => {
  service.CloudState.mockResolvedValue(signed)
  service.CloudHosts.mockResolvedValueOnce([
    { ...host, trust: "pinned", pinned: host.fingerprint },
  ]).mockResolvedValue([{ ...host, trust: "keyChanged", pinned: host.fingerprint, fingerprint: "000000000000" }])
  const page = open()
  page.connectCloud.mockRejectedValue(new Error("PEER_IDENTITY_MISMATCH"))
  await vi.waitFor(() => expect(page.root.textContent).toContain("已信任"))
  click("连接")
  await vi.waitFor(() => expect(page.root.textContent).toContain("原指纹 B00B 99FF 8877"))
  expect(page.cloudDisconnected).not.toHaveBeenCalled()
  page.cancel()
})
