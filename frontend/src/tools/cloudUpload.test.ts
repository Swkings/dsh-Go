// @vitest-environment jsdom
import { afterEach, beforeAll, expect, test, vi } from "vitest"
import { cloudUpload, uploadTarget } from "./cloudUpload"

const service = vi.hoisted(() => ({ CloudUploadTarget: vi.fn(), CloudUpload: vi.fn() }))
const watch = vi.hoisted(() => vi.fn())
const events = vi.hoisted(() => ({ On: vi.fn() }))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)
vi.mock("../api", () => ({ api: { watchCloud: watch } }))
vi.mock("@wailsio/runtime", () => ({ Events: events }))
vi.mock("../requestID", () => ({ requestID: () => crypto.randomUUID() }))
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

function click(label: string) {
  const b = [...document.querySelectorAll("button")].find(node => node.textContent === label)
  if (!b) throw new Error("missing button " + label)
  b.click()
}

async function fixture() {
  const page = new AbortController()
  let disconnect!: () => void
  const watcher = new Promise<void>(resolve => {
    disconnect = resolve
  })
  const stop = vi.fn(disconnect)
  watch.mockReturnValue(Object.assign(watcher, { cancel: stop }))
  service.CloudUploadTarget.mockResolvedValue({ id: "target", hostName: "Office" })
  const off = vi.fn()
  events.On.mockReturnValue(off)
  const target = await uploadTarget(page.signal)
  const button = cloudUpload(target!, "session", "Daily")
  const toast = document.createElement("div")
  toast.id = "notice"
  document.body.append(button, toast)
  button.click()
  return { button, disconnect, stop, off, page }
}

test("upload is hidden on unsupported hosts and local files are only selected on request", async () => {
  service.CloudUploadTarget.mockResolvedValue(null)
  expect(await uploadTarget()).toBeNull()
  expect(watch).not.toHaveBeenCalled()
  const { off, page, stop } = await fixture()
  expect(document.querySelector("dialog")?.textContent).toContain("Office · Daily")
  expect(service.CloudUpload).not.toHaveBeenCalled()
  service.CloudUpload.mockResolvedValue({ name: "test (1).txt", path: "./test (1).txt", bytes: 12 })
  click("选择文件并上传")
  await vi.waitFor(() => expect(document.querySelector("dialog")?.textContent).toContain("./test (1).txt"))
  expect(service.CloudUpload).toHaveBeenCalledWith("target", "session", expect.any(String))
  expect(off).toHaveBeenCalledOnce()
  page.abort()
  expect(stop).toHaveBeenCalledOnce()
})

test("a disconnected target hides existing buttons and cancels its pending file", async () => {
  const { button, disconnect, off } = await fixture()
  let fail!: () => void
  const pending = new Promise<void>((_, reject) => {
    fail = reject
  })
  const cancel = vi.fn(fail)
  service.CloudUpload.mockReturnValue(Object.assign(pending, { cancel }))
  click("选择文件并上传")
  const progress = events.On.mock.calls[0][1]
  progress({ data: { id: "unrelated", percent: 90 } })
  expect(document.body.textContent).not.toContain("90%")
  progress({ data: { id: service.CloudUpload.mock.calls[0][2], percent: 75, committing: false } })
  expect(document.body.textContent).toContain("75%")
  disconnect()
  await vi.waitFor(() => expect(cancel).toHaveBeenCalledOnce())
  expect(off).toHaveBeenCalledOnce()
  expect(button.hidden).toBe(true)
  expect(document.querySelector("dialog")).toBeNull()
})

test("uncertain commit asks for inspection and never resends", async () => {
  const { page } = await fixture()
  service.CloudUpload.mockRejectedValue(new Error("UPLOAD_COMMIT_UNKNOWN"))
  click("选择文件并上传")
  await vi.waitFor(() => expect(document.body.textContent).toContain("无法确认主机是否已保存文件"))
  expect(service.CloudUpload).toHaveBeenCalledOnce()
  page.abort()
})

test.each(["before", "after"])(
  "a disconnect %s the commit error leaves a warning outside the modal",
  async order => {
    const { disconnect } = await fixture()
    let fail!: () => void
    const pending = new Promise<void>((_, reject) => {
      fail = () => reject(new Error("UPLOAD_COMMIT_UNKNOWN"))
    })
    service.CloudUpload.mockReturnValue(Object.assign(pending, { cancel: fail }))
    click("选择文件并上传")
    events.On.mock.calls[0][1]({
      data: { id: service.CloudUpload.mock.calls[0][2], percent: 100, committing: true },
    })
    if (order === "after") {
      fail()
      await vi.waitFor(() => expect(document.querySelector("dialog")?.textContent).toContain("无法确认"))
    }
    disconnect()
    await vi.waitFor(() => expect(document.querySelector("dialog")).toBeNull())
    expect(document.getElementById("notice")?.textContent).toContain("无法确认主机是否已保存文件")
    expect(service.CloudUpload).toHaveBeenCalledOnce()
  },
)
