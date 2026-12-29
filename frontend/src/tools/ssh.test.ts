// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import type { ToolContext } from "../shell"
import { ssh } from "./ssh"

const service = vi.hoisted(() => ({
  SSHProfiles: vi.fn(),
  SaveSSHProfile: vi.fn(),
  PreviewSSHProfiles: vi.fn(),
  PendingSSHKey: vi.fn(),
  ForgetSSHProfile: vi.fn(),
}))
const mobile = vi.hoisted(() => vi.fn())
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)
vi.mock("@wailsio/runtime", () => ({ System: { IsMobile: mobile } }))
vi.mock("../api", () => ({ api: {} }))

const connectSSH = vi.fn()
const home = { name: "Home", user: "demo", address: "example.test:22", fingerprint: "" }
let dispose: ReturnType<typeof ssh.mount>

function click(text: string) {
  const control = [...document.querySelectorAll("button")].find(node => node.textContent === text)
  expect(control, text).toBeDefined()
  control!.click()
}

function mount(phone: boolean) {
  mobile.mockReturnValue(phone)
  dispose = ssh.mount(document.body, { connectSSH } as unknown as ToolContext)
  return Array.from(document.querySelectorAll("input"))
}

beforeEach(() => {
  vi.resetAllMocks()
  service.SSHProfiles.mockResolvedValue([])
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
})

afterEach(() => {
  dispose?.()
  vi.unstubAllEnvs()
  document.body.replaceChildren()
})

it("ArkWeb previews SSH metadata and connects only to existing loopback sessions", async () => {
  vi.stubEnv("MODE", "ohos")
  service.SSHProfiles.mockResolvedValue([home])
  const [, address, user, password, link] = mount(true)
  await vi.waitFor(() => expect(document.body.textContent).toContain("Home · demo@example.test:22"))
  expect(document.body.textContent).toContain("导入旧版 SSH 主机")
  expect(document.body.textContent).not.toMatch(/主机启动 DSH|known_hosts|SSH Agent/)
  expect(document.querySelector("select")).toBeNull()
  click("Home · demo@example.test:22")
  expect([address.value, user.value]).toEqual([home.address, home.user])
  password.value = "temporary"
  link.value = "once"
  click("连接主机")
  expect(connectSSH).toHaveBeenCalledExactlyOnceWith("once", home.address, home.user, "temporary")
  expect([password.value, link.value]).toEqual(["", ""])
})

it.each(["desktop", "ohos"])("%s previews legacy SSH entries safely", async mode => {
  vi.stubEnv("MODE", mode)
  service.PreviewSSHProfiles.mockResolvedValue([home])
  const [name, address, user, password, link] = mount(mode === "ohos")
  password.value = "transient"
  link.value = "transient"
  click("导入旧版 SSH 主机")
  await vi.waitFor(() => expect(document.querySelector("dialog")).not.toBeNull())
  click("Home · demo@example.test:22")
  expect([name.value, address.value, user.value, password.value, link.value]).toEqual([
    "Home",
    home.address,
    "demo",
    "",
    "",
  ])
  expect(service.SaveSSHProfile).not.toHaveBeenCalled()
  expect(connectSSH).not.toHaveBeenCalled()
  click("保存")
  await vi.waitFor(() =>
    expect(service.SaveSSHProfile).toHaveBeenCalledWith("Home", home.address, "demo", ""),
  )
})

it("requires explicit mobile fingerprint approval and does not replay a password", async () => {
  const [name, address, user, password, link] = mount(true)
  name.value = "Home"
  address.value = home.address
  user.value = home.user
  password.value = "transient"
  link.value = "once"
  connectSSH.mockRejectedValueOnce(new Error("ssh/verify-host"))
  service.PendingSSHKey.mockResolvedValue("sample-fingerprint")
  click("连接主机")
  await vi.waitFor(() =>
    expect(document.querySelector("dialog")?.textContent).toContain("sample-fingerprint"),
  )
  expect(service.SaveSSHProfile).not.toHaveBeenCalled()
  expect([password.value, link.value]).toEqual(["", ""])
  click("确定")
  await vi.waitFor(() =>
    expect(service.SaveSSHProfile).toHaveBeenCalledWith("Home", home.address, "demo", "sample-fingerprint"),
  )
  expect(connectSSH).toHaveBeenCalledTimes(1)
})

it("a changed mobile key is blocked without prompting for trust", async () => {
  mount(true)
  connectSSH.mockRejectedValueOnce(new Error("ssh/unknown-or-changed-host"))
  click("连接主机")
  await vi.waitFor(() => expect(document.body.textContent).toContain("已阻止连接"))
  expect(service.PendingSSHKey).not.toHaveBeenCalled()
  expect(document.querySelector("dialog")).toBeNull()
})

it("deleting a saved entry requires confirmation and refreshes from the service", async () => {
  service.SSHProfiles.mockResolvedValueOnce([home])
  mount(false)
  await vi.waitFor(() => expect(document.body.textContent).toContain("Home"))
  click("忘记")
  expect(service.ForgetSSHProfile).not.toHaveBeenCalled()
  click("确定")
  await vi.waitFor(() => expect(document.body.textContent).not.toContain("Home"))
  expect(service.ForgetSSHProfile).toHaveBeenCalledWith(home.address, home.user)
})

it("requires explicit approval for the installed remote host and never passes a pasted link to managed mode", async () => {
  const [, address, user, password, link] = mount(false)
  address.value = home.address
  user.value = home.user
  password.value = "one-shot"
  link.value = "once"
  const mode = document.querySelector("select")!
  mode.value = "managed"
  mode.dispatchEvent(new Event("change"))
  expect(link.value).toBe("")
  expect(link.parentElement?.hidden).toBe(true)
  click("连接主机")
  expect(document.querySelector("dialog")?.textContent).toContain("demo@example.test:22")
  expect(connectSSH).not.toHaveBeenCalled()
  click("取消")
  await vi.waitFor(() => expect(document.querySelector("button.primary:enabled")).not.toBeNull())
  expect(connectSSH).not.toHaveBeenCalled()
  connectSSH.mockRejectedValueOnce(new Error("ssh/agent-start-failed"))
  click("连接主机")
  click("确定")
  await vi.waitFor(() => expect(document.body.textContent).toContain("Node.js 22"))
  expect(connectSSH).toHaveBeenCalledExactlyOnceWith("", home.address, home.user, "one-shot", "managed")
  expect(password.value).toBe("")
})

it("never starts remote services implicitly when a manual link is blank", async () => {
  const [, address, user] = mount(false)
  address.value = home.address
  user.value = home.user
  click("连接主机")
  await vi.waitFor(() => expect(connectSSH).toHaveBeenCalledExactlyOnceWith("", home.address, home.user, ""))
  expect(document.querySelector("dialog")).toBeNull()
})

it("closes a pending managed connection on navigation without falling back to the SSH agent", async () => {
  const [, address, user, password] = mount(false)
  address.value = home.address
  user.value = home.user
  password.value = "one-shot"
  const mode = document.querySelector("select")!
  mode.value = "managed"
  mode.dispatchEvent(new Event("change"))
  click("连接主机")
  const stale = document.querySelector<HTMLButtonElement>("dialog .danger")!
  expect(stale).not.toBeNull()
  const other = document.createElement("dialog")
  document.body.append(other)
  other.showModal()
  dispose?.()
  expect(password.value).toBe("")
  expect(stale.isConnected).toBe(false)
  expect(other.open).toBe(true)
  stale.click()
  await Promise.resolve()
  expect(connectSSH).not.toHaveBeenCalled()
})

it.each(["name", "address", "user", "mode", "saved"])(
  "discards delayed host verification after a change to %s",
  async field => {
    let resolve!: (fingerprint: string) => void
    service.SSHProfiles.mockResolvedValue([home])
    service.PendingSSHKey.mockReturnValue(new Promise<string>(done => (resolve = done)))
    connectSSH.mockRejectedValue(new Error("ssh/verify-host"))
    const [name, address, user, password, link] = mount(true)
    name.value = "Work"
    address.value = "work.invalid:22"
    user.value = "demo"
    password.value = link.value = "temporary"
    click("连接主机")
    await vi.waitFor(() => expect(service.PendingSSHKey).toHaveBeenCalledWith("work.invalid:22", "demo"))
    if (field === "mode") {
      const mode = document.querySelector("select")!
      mode.value = "managed"
      mode.dispatchEvent(new Event("change"))
    } else if (field === "saved") {
      click("Home · demo@example.test:22")
    } else {
      const input = { name, address, user }[field as "name" | "address" | "user"]
      input.value = "changed"
      input.dispatchEvent(new Event("input"))
    }
    resolve("old fingerprint")
    await vi.waitFor(() => expect(document.querySelector("button.primary:enabled")).not.toBeNull())
    expect(document.querySelector("dialog")).toBeNull()
    expect(document.body.textContent).not.toContain("指纹已保存")
    expect(service.SaveSSHProfile).not.toHaveBeenCalled()
  },
)

it("blocks stale trust and forget callbacks after leaving SSH", async () => {
  service.SSHProfiles.mockResolvedValue([home])
  service.PendingSSHKey.mockResolvedValue("placeholder fingerprint")
  connectSSH.mockRejectedValue(new Error("ssh/verify-host"))
  const [, address, user] = mount(true)
  address.value = home.address
  user.value = home.user
  click("连接主机")
  await vi.waitFor(() => expect(document.querySelector("dialog")?.textContent).toContain("核对 SSH 指纹"))
  const trust = document.querySelector<HTMLButtonElement>("dialog .danger")!
  click("取消")
  click("忘记")
  const forget = document.querySelector<HTMLButtonElement>("dialog .danger")!
  dispose?.()
  expect(document.querySelector("dialog")).toBeNull()
  trust.click()
  forget.click()
  await Promise.resolve()
  expect(service.SaveSSHProfile).not.toHaveBeenCalled()
  expect(service.ForgetSSHProfile).not.toHaveBeenCalled()
})
