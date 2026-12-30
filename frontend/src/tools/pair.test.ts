// @vitest-environment jsdom
import QRCode from "qrcode"
import { expect, test, vi } from "vitest"
import { pair, readPairCode } from "./pair"
import { readQRCode } from "./pairImage"
import { connectPage } from "../connect"
import type { ToolContext } from "../shell"

const api = vi.hoisted(() => ({
  savedComputers: vi.fn().mockResolvedValue([]),
  forgetComputer: vi.fn(),
  readComputerSettings: vi.fn(),
  saveComputerSettings: vi.fn(),
  previewLegacyComputers: vi.fn(),
}))
vi.mock("../api", () => ({ api }))

test("ArkWeb offers pairing and legacy computer checks without desktop controls or camera", () => {
  vi.stubEnv("MODE", "ohos")
  try {
    const ctx = { open: vi.fn(), connectPair: vi.fn() }
    const page = connectPage(ctx as unknown as ToolContext, true)
    expect(page.textContent).not.toMatch(/连接这台电脑|管理本机引擎/)
    ;[...page.querySelectorAll("button")].find(b => b.textContent === "配对电脑")!.click()
    expect(ctx.open).toHaveBeenCalledExactlyOnceWith("pair")
    page.querySelector<HTMLButtonElement>(".connect-cloud")!.click()
    expect(ctx.open).toHaveBeenLastCalledWith("cloudAccount")
    const root = document.createElement("div")
    const dispose = pair.mount(root, ctx as unknown as ToolContext)
    expect(root.textContent).toContain("核对旧版电脑")
    expect(root.textContent).toContain("从图片识别")
    const image = root.querySelector<HTMLInputElement>("input[type=file]")!
    expect(image.accept).toBe("image/png,image/jpeg,image/webp")
    expect(image.hasAttribute("capture")).toBe(false)
    const link = root.querySelector<HTMLInputElement>("input[type=password]")!
    link.value = "dshgo://pair?v=1&n=test"
    ;[...root.querySelectorAll("button")].find(b => b.textContent === "配对并连接")!.click()
    expect(ctx.connectPair).toHaveBeenCalledExactlyOnceWith("dshgo://pair?v=1&n=test", "DSH Go", "", false)
    dispose?.()
  } finally {
    vi.unstubAllEnvs()
  }
})

test("the generated QR can be read offline without opening arbitrary links", async () => {
  function qr(text: string): ImageData {
    const { modules } = QRCode.create(text)
    const width = (modules.size + 8) * 6
    const data = new Uint8ClampedArray(width * width * 4).fill(255)
    for (let y = 0; y < width; y++) {
      for (let x = 0; x < width; x++) {
        const i = Math.floor(y / 6) - 4,
          j = Math.floor(x / 6) - 4
        if (i < 0 || j < 0 || i >= modules.size || j >= modules.size || !modules.get(i, j)) continue
        const index = (y * width + x) * 4
        data.fill(0, index, index + 3)
      }
    }
    return { data, width, height: width } as ImageData
  }
  const link = "dshgo://pair?v=1&n=test"
  expect(await readPairCode(qr(link))).toBe(link)
  const account = "https://server.test/pair#v1." + "a".repeat(43)
  expect(await readQRCode(qr(account))).toBe(account)
  await expect(readPairCode(qr(account))).rejects.toThrow("配对码")
  await expect(readPairCode(qr("https://example.com/"))).rejects.toThrow("配对码")
})

test("changing pairing targets clears relay credentials and requires a new click", async () => {
  const root = document.createElement("div")
  const connectPair = vi.fn().mockResolvedValue(undefined)
  pair.mount(root, { connectPair } as unknown as ToolContext)
  const [link, token] = root.querySelectorAll<HTMLInputElement>("input[type=password]")
  token.value = "previous"
  link.value = "dshgo://pair?v=1&r=https%3A%2F%2Frelay.example.com&n=test"
  link.dispatchEvent(new Event("input"))
  expect(token.value).toBe("")
  expect(root.textContent).toContain("relay.example.com")
  expect(connectPair).not.toHaveBeenCalled()
  const value = link.value
  ;[...root.querySelectorAll("button")].find(b => b.textContent === "配对并连接")!.click()
  expect(connectPair).toHaveBeenCalledWith(value, "DSH Go", "", false)
  expect(link.value).toBe("")
})

test("remember is opt-in, and saved computers reconnect by id without a link", async () => {
  const root = document.createElement("div")
  const connectPair = vi.fn()
  const connectSaved = vi.fn()
  api.savedComputers.mockResolvedValueOnce([{ id: "remote", name: "办公室" }])
  pair.mount(root, { connectPair, connectSaved } as unknown as ToolContext)
  await vi.waitFor(() => expect(root.textContent).toContain("办公室"))
  const click = (label: string) =>
    [...root.querySelectorAll("button")].find(b => b.textContent === label)!.click()
  click("连接")
  expect(connectSaved).toHaveBeenCalledWith("remote", false)
  click("局域网查找并连接")
  expect(connectSaved).toHaveBeenCalledWith("remote", true)
  expect(connectPair).not.toHaveBeenCalled()
  const link = root.querySelector<HTMLInputElement>("input[type=password]")!
  link.value = "dshgo://pair?v=1&n=test"
  root.querySelector<HTMLInputElement>("input[type=checkbox]")!.click()
  click("配对并连接")
  expect(connectPair).toHaveBeenCalledWith("dshgo://pair?v=1&n=test", "DSH Go", "", true)
  expect(link.value).toBe("")
})

test("a legacy computer requires a new link and clears secrets on identity changes", async () => {
  const root = document.createElement("div")
  const connectPair = vi.fn().mockRejectedValue(new Error("gateway/computer-changed"))
  const fingerprint = "ab".repeat(32)
  api.previewLegacyComputers.mockResolvedValue([
    { name: "First", fingerprint: "00".repeat(32) },
    { name: "Second", fingerprint },
  ])
  const dispose = pair.mount(root, { connectPair } as unknown as ToolContext)
  const button = (name: string) => [...root.querySelectorAll("button")].find(b => b.textContent === name)!
  const [link, token] = root.querySelectorAll<HTMLInputElement>("input[type=password]")
  link.value = token.value = "stale"
  button("核对旧版电脑").click()
  await vi.waitFor(() => expect(root.textContent).toContain("First"))
  expect(link.value + token.value).toBe("")
  expect(button("重新连接").hidden).toBe(true)
  link.value = token.value = "stale"
  const choice = root.querySelector("select")!
  choice.value = fingerprint
  choice.dispatchEvent(new Event("change"))
  expect(link.value + token.value).toBe("")
  expect(connectPair).not.toHaveBeenCalled()
  link.value = "dshgo://pair?v=1&n=new"
  button("配对并连接").click()
  expect(connectPair).toHaveBeenCalledExactlyOnceWith(
    "dshgo://pair?v=1&n=new",
    "DSH Go",
    "",
    false,
    fingerprint,
  )
  await vi.waitFor(() => expect(root.textContent).toContain("公钥不符"))
  link.value = token.value = "stale"
  button("取消核对").click()
  expect(link.value + token.value).toBe("")
  expect(button("重新连接").hidden).toBe(false)
  link.value = token.value = "left on page"
  dispose?.()
  expect(link.value + token.value).toBe("")
})

test("editing a saved computer clears transient credentials when changing relay or closing", async () => {
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
  const host = { id: "pc", name: "Home" }
  api.savedComputers
    .mockResolvedValueOnce([host])
    .mockResolvedValueOnce([{ ...host, name: "Office" }])
  api.readComputerSettings.mockResolvedValue({
    name: host.name,
    relay: "https://relay.test",
    hasToken: true,
    revision: "first",
  })
  api.saveComputerSettings.mockResolvedValue(undefined)
  const connectSaved = vi.fn()
  const root = document.createElement("div")
  const dispose = pair.mount(root, { connectSaved } as unknown as ToolContext)
  const edit = () => [...root.querySelectorAll("button")].find(b => b.textContent === "编辑")!.click()
  await vi.waitFor(() => expect(root.textContent).toContain("Home"))
  edit()
  await vi.waitFor(() => expect(document.querySelector("dialog input")).not.toBeNull())
  const [name, relay, token, clear] = document.querySelectorAll<HTMLInputElement>("dialog input")
  expect([name.value, relay.value, token.value]).toEqual(["Home", "https://relay.test", ""])
  name.value = "Office"
  token.value = "temporary"
  clear.click()
  expect(token.value).toBe("")
  expect(token.disabled).toBe(true)
  clear.click()
  token.value = "temporary"
  relay.value = "https://next.test"
  relay.dispatchEvent(new Event("input"))
  expect(token.value).toBe("")
  expect(clear.closest("label")!.hidden).toBe(true)
  token.value = "replacement"
  ;[...document.querySelectorAll<HTMLButtonElement>("dialog button")].find(b => b.textContent === "保存")!.click()
  expect(token.value).toBe("")
  expect(api.saveComputerSettings).toHaveBeenCalledExactlyOnceWith(
    host.id,
    "first",
    "Office",
    "https://next.test",
    "replacement",
    false,
  )
  await vi.waitFor(() => expect(root.textContent).toContain("Office"))
  edit()
  await vi.waitFor(() => expect(document.querySelector("dialog input")).not.toBeNull())
  const pending = document.querySelector<HTMLInputElement>('dialog input[type="password"]')!
  pending.value = "temporary"
  dispose?.()
  expect(pending.value).toBe("")
  expect(document.querySelector("dialog")).toBeNull()
  expect(api.saveComputerSettings).toHaveBeenCalledOnce()
  expect(connectSaved).not.toHaveBeenCalled()
})
