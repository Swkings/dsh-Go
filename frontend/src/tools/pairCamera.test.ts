// @vitest-environment jsdom
import QRCode from "qrcode"
import { afterEach, beforeEach, expect, test, vi } from "vitest"
import type { CameraBridge } from "../camera"
import type { ToolContext } from "../shell"
import { startCloudPairing } from "./cloudPairing"
import { pair } from "./pair"

const api = vi.hoisted(() => ({ savedComputers: async () => [], previewLegacyComputers: vi.fn() }))
const service = vi.hoisted(() => ({
  CloudResolvePairing: vi.fn(),
  CloudClaimPairing: vi.fn(),
  CloudCancelPairing: vi.fn().mockResolvedValue(undefined),
}))
vi.mock("../api", () => ({ api }))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)

const computer = "dshgo://pair?v=1&n=Office"
const server = "https://server.test"
const remote = server + "/pair#v1." + "a".repeat(43)
const button = (text: string) => [...document.querySelectorAll("button")].find(b => b.textContent === text)!
const link = () => document.querySelector<HTMLInputElement>("input[type=password]")!
const photo = () => button("拍照识别")

beforeEach(() => {
  service.CloudResolvePairing.mockResolvedValue({
    name: "Desk",
    platform: "linux",
    server,
    id: "offer",
    fingerprint: "ab".repeat(32),
    expiresAt: Date.now() + 10000,
  })
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
})

afterEach(() => {
  vi.unstubAllGlobals()
  vi.unstubAllEnvs()
  vi.restoreAllMocks()
  vi.clearAllMocks()
  document.body.replaceChildren()
})

function mount() {
  const connectPair = vi.fn()
  const root = document.createElement("div")
  document.body.append(root)
  const close = pair.mount(root, { connectPair } as unknown as ToolContext)
  return { connectPair, close }
}

function android() {
  const postMessage = vi.fn()
  const bridge: CameraBridge = { postMessage, onmessage: null }
  vi.stubGlobal("dshCamera", bridge)
  const reply = (data: string | ArrayBuffer = new Uint8Array([0, 2, 255, 216, 255]).buffer) =>
    bridge.onmessage!(new MessageEvent("message", { data }))
  return { postMessage, reply }
}

// The browser supplies pixels. Exercise the production scanner and jsQR on a real code.
function bitmap(text: string) {
  const { modules } = QRCode.create(text)
  const width = (modules.size + 8) * 5
  const data = new Uint8ClampedArray(width * width * 4).fill(255)
  for (let y = 0; y < modules.size; y++) {
    for (let x = 0; x < modules.size; x++) {
      if (!modules.get(y, x)) continue
      for (let i = 0; i < 5; i++) {
        const start = (((y + 4) * 5 + i) * width + (x + 4) * 5) * 4
        data.fill(0, start, start + 20)
      }
    }
  }
  const close = vi.fn()
  const create = vi.fn(async () => ({ width, height: width, close }))
  vi.stubGlobal("createImageBitmap", create)
  vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue({
    drawImage: vi.fn(),
    getImageData: () => ({ width, height: width, data }),
  } as unknown as CanvasRenderingContext2D)
  return { create, close }
}

test("Android camera fills only the reviewed computer field and preserves the old identity constraint", async () => {
  const fingerprint = "ab".repeat(32)
  api.previewLegacyComputers.mockResolvedValue([{ name: "Old", fingerprint }])
  const { create, close } = bitmap(computer)
  const { postMessage, reply } = android()
  const page = mount()
  button("核对旧版电脑").click()
  await vi.waitFor(() => expect(document.querySelector("select")!.value).toBe(fingerprint))
  const relay = document.querySelectorAll<HTMLInputElement>("input[type=password]")[1]
  relay.value = "prior"
  expect(postMessage).not.toHaveBeenCalled()
  photo().click()
  expect(postMessage).toHaveBeenCalledExactlyOnceWith("take")
  reply()
  await vi.waitFor(() => expect(link().value).toBe(computer))
  expect(create).toHaveBeenCalledOnce()
  expect(close).toHaveBeenCalledOnce()
  expect(relay.value).toBe("")
  expect(document.body.textContent).toContain("Office")
  expect(page.connectPair).not.toHaveBeenCalled()
  button("配对并连接").click()
  expect(page.connectPair).toHaveBeenCalledExactlyOnceWith(computer, "DSH Go", "", false, fingerprint)
  page.close?.()
})

test("a cancelled, superseded or disposed capture never replaces a link", async () => {
  const { create } = bitmap(computer)
  const { reply } = android()
  const page = mount()
  const field = link()
  field.value = "existing"
  photo().click()
  reply("cancel")
  await vi.waitFor(() => expect(photo().disabled).toBe(false))
  expect(field.value).toBe("existing")
  photo().click()
  field.value = "newer"
  field.dispatchEvent(new Event("input"))
  reply()
  await vi.waitFor(() => expect(photo().disabled).toBe(false))
  expect(field.value).toBe("newer")
  photo().click()
  page.close?.()
  reply()
  await vi.waitFor(() => expect(photo().disabled).toBe(false))
  expect(field.value).toBe("")
  expect(create).not.toHaveBeenCalled()
  expect(page.connectPair).not.toHaveBeenCalled()
})

test("iOS uses a separate rear camera input and waits for an explicit cloud identity check", async () => {
  vi.stubGlobal("_wails", { environment: { OS: "ios" } })
  const { close } = bitmap(remote)
  const dispose = startCloudPairing(server, "Mobile", String, vi.fn())
  const album = document.querySelector<HTMLInputElement>("input[type=file]")!
  expect(album.hasAttribute("capture")).toBe(false)
  photo().click()
  const camera = document.querySelector<HTMLInputElement>("input[capture=environment]")!
  expect(camera.accept).toBe("image/*")
  expect(camera.multiple).toBe(false)
  Object.defineProperty(camera, "files", { value: [new File(["photo"], "camera.jpg")] })
  camera.dispatchEvent(new Event("change"))
  await vi.waitFor(() => expect(link().value).toBe(remote))
  expect(close).toHaveBeenCalledOnce()
  expect(camera.isConnected).toBe(false)
  expect(album.isConnected).toBe(true)
  expect(document.body.textContent).not.toContain(remote)
  expect(service.CloudResolvePairing).not.toHaveBeenCalled()
  button("核对主机身份").click()
  await vi.waitFor(() => expect(button("指纹一致，继续配对")).toBeDefined())
  expect(service.CloudResolvePairing).toHaveBeenCalledExactlyOnceWith(server, "Mobile", remote)
  expect(service.CloudClaimPairing).not.toHaveBeenCalled()
  dispose()
})

test("new input during local QR decoding takes precedence over the photo", async () => {
  const { reply } = android()
  const { create, close } = bitmap(computer)
  let release!: () => void
  create.mockImplementationOnce(async () => {
    await new Promise<void>(resolve => {
      release = resolve
    })
    return { width: 1, height: 1, close }
  })
  const page = mount()
  photo().click()
  reply()
  await vi.waitFor(() => expect(create).toHaveBeenCalledOnce())
  link().value = "dshgo://pair?v=1&n=Newer"
  link().dispatchEvent(new Event("input"))
  release()
  await vi.waitFor(() => expect(close).toHaveBeenCalledOnce())
  expect(link().value).toContain("Newer")
  expect(document.body.textContent).not.toContain("Office")
  expect(page.connectPair).not.toHaveBeenCalled()
  page.close?.()
})

test("the cloud album still opens the review while a late camera result is discarded", async () => {
  const { reply } = android()
  const { create } = bitmap(remote)
  const dispose = startCloudPairing(server, "Mobile", String, vi.fn())
  const take = photo()
  take.click()
  const album = document.querySelector<HTMLInputElement>("input[type=file]")!
  Object.defineProperty(album, "files", { value: [new File(["album"], "pair.png")] })
  album.dispatchEvent(new Event("change"))
  reply()
  await vi.waitFor(() => expect(button("指纹一致，继续配对")).toBeDefined())
  expect(create).toHaveBeenCalledOnce()
  expect(service.CloudResolvePairing).toHaveBeenCalledExactlyOnceWith(server, "Mobile", remote)
  expect(service.CloudClaimPairing).not.toHaveBeenCalled()
  dispose()
})

test("no pending camera result can restart a closed cloud pairing dialog", async () => {
  const { reply } = android()
  const { create } = bitmap(remote)
  const dispose = startCloudPairing(server, "Mobile", String, vi.fn())
  const field = link()
  const take = photo()
  take.click()
  dispose()
  reply()
  await vi.waitFor(() => expect(take.disabled).toBe(false))
  expect(create).not.toHaveBeenCalled()
  expect(field.value).toBe("")
  expect(service.CloudResolvePairing).not.toHaveBeenCalled()
})

test("neither desktop nor ArkWeb offers camera capture", () => {
  mount()
  expect(photo()).toBeUndefined()
  vi.stubEnv("MODE", "ohos")
  android()
  const dispose = startCloudPairing(server, "Mobile", String, vi.fn())
  expect(photo()).toBeUndefined()
  dispose()
})
