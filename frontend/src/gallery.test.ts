// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import { Composer, Draft } from "./composer"
import type { CameraBridge } from "./camera"
import { Chat } from "./chat"
import { addFiles } from "./promptFiles"
import { applyLanguage, languages, tr } from "./i18n"

const mobile = vi.hoisted(() => vi.fn())
const ios = vi.hoisted(() => vi.fn())
vi.mock("@wailsio/runtime", () => ({ System: { IsMobile: mobile, IsIOS: ios } }))
vi.mock("./api", () => ({ api: { commands: async () => [], onChat: vi.fn(), unwatch: vi.fn() } }))
vi.mock("../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => ({}))

const jpeg = new File([new Uint8Array([255, 216, 255]), "metadata"], "private-name.txt", {
  type: "text/plain",
})
const png = new File([new Uint8Array([137, 80, 78, 71, 13, 10, 26, 10])], "snapshot.png")
const note = new File(["notes"], "notes.txt", { type: "image/jpeg" })
const list = (...files: File[]) => files as unknown as FileList
const MiB = 1024 * 1024

beforeEach(() => {
  mobile.mockReturnValue(true)
  ios.mockReturnValue(false)
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
    },
  )
})

afterEach(async () => {
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  await applyLanguage("zh")
  document.body.replaceChildren()
})

function codecs(width = 4000, height = 3000) {
  const close = vi.fn()
  const decode = vi.fn(async (_file: Blob) => ({ width, height, close }))
  vi.stubGlobal("createImageBitmap", decode)
  const draw = vi.fn()
  vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue({
    drawImage: draw,
  } as unknown as CanvasRenderingContext2D)
  const encode = vi
    .spyOn(HTMLCanvasElement.prototype, "toBlob")
    .mockImplementation((done, type) => done(new Blob(["copy"], { type })))
  return { decode, close, draw, encode }
}

function setup(session = true) {
  const send = vi.fn(async (_draft: Draft) => {})
  const composer = new Composer(send, vi.fn(), { session })
  const draft = new Draft()
  document.body.append(composer.root)
  composer.fill(draft, false)
  if (session) composer.bindSession("A", "one")
  return { composer, draft, send }
}

function input() {
  return document.querySelector<HTMLInputElement>('.composer input[type="file"]')!
}
function attach() {
  document.querySelector<HTMLButtonElement>(".compose-bar button")!.click()
}
function choose(index: number) {
  attach()
  document.querySelectorAll<HTMLButtonElement>(".attachment-choice > button")[index].click()
}
function returnFiles(picker: HTMLInputElement, ...files: File[]) {
  Object.defineProperty(picker, "files", { value: list(...files), configurable: true })
  picker.dispatchEvent(new Event("change"))
}

function androidCamera() {
  const postMessage = vi.fn()
  const camera: CameraBridge = { postMessage, onmessage: null }
  vi.stubGlobal("dshCamera", camera)
  const reply = (value: string | number[]) => {
    const data = typeof value === "string" ? value : new Uint8Array(value).buffer
    camera.onmessage!(new MessageEvent("message", { data }))
  }
  return { postMessage, reply, camera }
}

it("launches the Android camera only on request and attaches just one normalized image to the draft", async () => {
  const { postMessage, reply, camera } = androidCamera()
  const { draft, send } = setup()
  const { decode } = codecs()
  const click = vi.spyOn(input(), "click")
  draft.requestID = "prior"
  attach()
  const take = document.querySelectorAll<HTMLButtonElement>(".attachment-choice > button")[1]
  expect(take.textContent).toContain("拍照")
  expect(postMessage).not.toHaveBeenCalled()
  take.click()
  expect(click).not.toHaveBeenCalled()
  expect(postMessage).toHaveBeenCalledExactlyOnceWith("take")
  expect(draft.loading).toBe(true)
  const text = document.querySelector("textarea")!
  text.value = "still here"
  text.dispatchEvent(new Event("input"))
  reply([0, 0, 255, 216])
  expect(draft.images).toEqual([])
  reply([0, 2, 255, 1])
  await vi.waitFor(() => expect(draft.loading).toBe(false))
  expect(camera.onmessage).toBeNull()
  expect(draft.text).toBe("still here")
  expect(draft.images).toEqual([{ name: "image-1.jpg", mediaType: "image/jpeg", data: "/9j/AQ==" }])
  expect(draft.files).toEqual([])
  expect(draft.requestID).toBe("")
  expect(decode).not.toHaveBeenCalled()
  expect(send).not.toHaveBeenCalled()
})

it("preserves the draft on camera cancellation, failure or a late result after a conversation switch", async () => {
  const { postMessage, reply } = androidCamera()
  const { composer, draft } = setup()
  draft.text = "keep"
  draft.requestID = "prior"
  draft.problem = "existing"
  choose(1)
  reply("cancel")
  await vi.waitFor(() => expect(draft.loading).toBe(false))
  expect(draft.problem).toBe("existing")
  choose(1)
  reply("error")
  await vi.waitFor(() => expect(draft.loading).toBe(false))
  expect(draft.problem).toContain("无法拍照")
  postMessage.mockImplementationOnce(() => {
    throw new Error("private")
  })
  choose(1)
  await vi.waitFor(() => expect(draft.loading).toBe(false))
  expect(draft.problem).not.toContain("private")
  choose(1)
  reply([0, 2, 1, 2, 3])
  await vi.waitFor(() => expect(draft.loading).toBe(false))
  expect(draft.problem).toContain("PNG")
  draft.problem = ""
  choose(1)
  composer.bindSession("B", "two")
  composer.bindSession("A", "one")
  reply([0, 3, 137, 80, 78, 71, 13, 10, 26, 10])
  await new Promise(resolve => setTimeout(resolve, 0))
  expect(draft).toMatchObject({ images: [], files: [], requestID: "prior", text: "keep", problem: "", loading: false })
})

it("does not open the camera after the attachment budget is exhausted", () => {
  const { postMessage } = androidCamera()
  const { draft } = setup()
  draft.files.push(...Array(9).fill({ file: note }))
  choose(1)
  expect(postMessage).not.toHaveBeenCalled()
  expect(draft.problem).toContain("9")
})

it("uses single iOS capture with gallery processing and restores normal file and album selection", async () => {
  ios.mockReturnValue(true)
  const { draft, send } = setup()
  const { decode } = codecs()
  choose(1)
  expect(input().multiple).toBe(false)
  expect(input().getAttribute("capture")).toBe("environment")
  expect(input().accept).toBe("image/*")
  returnFiles(input(), jpeg)
  await vi.waitFor(() => expect(draft.images).toHaveLength(1))
  expect(draft.images[0]).toEqual({ name: "image-1.jpg", mediaType: "image/jpeg", data: btoa("copy") })
  expect(decode).toHaveBeenCalledOnce()
  expect(send).not.toHaveBeenCalled()
  choose(2)
  expect(input().multiple).toBe(true)
  expect(input().hasAttribute("capture")).toBe(false)
  expect(input().accept).toBe("")
  choose(0)
  expect(input().multiple).toBe(true)
  expect(input().accept).toBe("image/*")
  expect(input().hasAttribute("capture")).toBe(false)
})

it("adds gallery copies on mobile, preserves text edited during selection, and retries identical bytes", async () => {
  const { decode, close, draw, encode } = codecs()
  const { composer, draft, send } = setup()
  draft.requestID = "prior"
  choose(0)
  expect(input().multiple).toBe(true)
  expect(input().accept).toBe("image/*")
  expect(input().hasAttribute("capture")).toBe(false)
  const text = document.querySelector("textarea")!
  text.value = "keep "
  text.dispatchEvent(new Event("input"))
  returnFiles(input(), jpeg, png)
  await vi.waitFor(() => expect(draft.images).toHaveLength(2))
  expect(draft.text).toBe("keep ")
  expect(draft.images).toEqual([
    { name: "image-1.jpg", mediaType: "image/jpeg", data: btoa("copy") },
    { name: "image-2.png", mediaType: "image/png", data: btoa("copy") },
  ])
  expect(draft.requestID).toBe("")
  expect(send).not.toHaveBeenCalled()
  expect(draw.mock.calls[0].slice(1)).toEqual([0, 0, 2560, 1920])
  expect(encode).toHaveBeenCalledWith(expect.any(Function), "image/jpeg", 0.88)
  expect(close).toHaveBeenCalledTimes(2)
  const attempts: string[] = []
  send.mockImplementation(async draft => {
    attempts.push(JSON.stringify([draft.requestID, draft.text, draft.images]))
    if (attempts.length === 1) throw new Error("lost")
  })
  composer.submitDraft()
  await vi.waitFor(() => expect(draft.problem).toBe("lost"))
  composer.submitDraft()
  await vi.waitFor(() => expect(draft.images).toHaveLength(0))
  expect(attempts).toEqual([attempts[0], attempts[0]])
  expect(decode).toHaveBeenCalledTimes(2)
})

it("keeps original content for file picks and never downgrades an unsupported gallery item to a file", async () => {
  const { draft } = setup()
  const { decode, draw, close } = codecs(24, 32)
  choose(0)
  returnFiles(input(), note, jpeg)
  await vi.waitFor(() => expect(draft.images).toHaveLength(1))
  expect(draw.mock.calls[0].slice(1)).toEqual([0, 0, 24, 32])
  expect(draft.problem).toContain("无法处理")
  expect(draft.files).toEqual([])
  choose(1)
  expect(input().accept).toBe("")
  returnFiles(input(), note, jpeg)
  await vi.waitFor(() => expect(draft.images).toHaveLength(2))
  expect(draft.files[0].file).toBe(note)
  expect(atob(draft.images[1].data)).toContain("metadata")
  expect(draft.images[1].name).toBe(jpeg.name)
  expect(decode).toHaveBeenCalledTimes(1)
  expect(close).toHaveBeenCalledTimes(1)
})

it("only commits an HEIC still when the runtime can decode it and encode the requested format", async () => {
  const { draft } = setup()
  const { decode, encode, close } = codecs()
  const heic = new File(["....ftypheic"], "shot.jpg")
  decode.mockRejectedValueOnce(new Error("sensitive source"))
  encode.mockImplementationOnce(done => done(null))
  choose(0)
  returnFiles(input(), heic, heic, heic)
  await vi.waitFor(() => expect(draft.images).toHaveLength(1))
  expect(decode.mock.calls[0][0].type).toBe("image/heic")
  expect(draft.images[0].mediaType).toBe("image/jpeg")
  expect(draft.problem).toContain("无法处理")
  expect(draft.problem).not.toContain("sensitive")
  expect(close).toHaveBeenCalledTimes(2)
  expect(draft.files).toHaveLength(0)
})

it("enforces item count, original file size and re-encoded byte limits including prior documents", async () => {
  const { draft } = setup()
  const { decode, encode } = codecs()
  const selection = { gallery: true, current: () => true }
  const sized = (length: number) => Object.defineProperty(new File([jpeg], "big.jpg"), "size", { value: length })
  const add = (...files: File[]) => addFiles(list(...files), draft.images, draft.files, true, true, selection)
  expect(await add(sized(200 * MiB + 1))).toContain("MiB")
  expect(decode).not.toHaveBeenCalled()
  encode.mockImplementationOnce((done, type) =>
    done(Object.defineProperty(new Blob(["copy"], { type }), "size", { value: 20 * MiB + 1 })),
  )
  expect(await add(jpeg)).toContain("MiB")
  expect(draft.images).toEqual([])
  draft.files.push({ file: sized(200 * MiB) }, { file: sized(200 * MiB - 4) })
  expect(await add(sized(200 * MiB), png)).toContain("MiB")
  expect(draft.images).toHaveLength(1)
  draft.files.length = 0
  expect(await add(...Array(9).fill(png))).toContain("9")
  expect(draft.images).toHaveLength(9)
  expect(decode).toHaveBeenCalledTimes(11)
})

it("retires open menus, pending inputs and read errors on host, conversation and scope changes", async () => {
  const { composer, draft } = setup()
  const { decode } = codecs()
  attach()
  const button = document.querySelector<HTMLButtonElement>(".attachment-choice > button")!
  composer.bindSession("B", "two")
  composer.bindSession("A", "one")
  button.click()
  expect(document.querySelector(".attachment-choice")).toBeNull()
  choose(1)
  const previous = input()
  composer.fill(new Draft(), false)
  composer.fill(draft, false)
  returnFiles(previous, note)
  expect(draft.loading).toBe(false)
  choose(0)
  let reject!: (error: Error) => void
  const wait = new Promise<never>((_, fail) => (reject = fail))
  decode
    .mockImplementationOnce(async () => ({ width: 1, height: 1, close: vi.fn() }))
    .mockImplementationOnce(() => wait)
  returnFiles(input(), png, jpeg)
  await vi.waitFor(() => expect(decode).toHaveBeenCalledTimes(2))
  composer.bindSession("A", "new")
  expect(draft.loading).toBe(false)
  reject(new Error("private"))
  await new Promise(resolve => setTimeout(resolve, 0))
  expect(draft.images).toEqual([])
  expect(draft.files).toEqual([])
  expect(draft.problem).toBe("")
  const old = input()
  composer.syncing(true)
  composer.syncing(false)
  returnFiles(old, note)
  expect(draft.loading).toBe(false)
})

it("keeps the active chooser on a temporary OS handoff but cancels it when leaving chat", async () => {
  const chat = new Chat(vi.fn(), vi.fn(), vi.fn())
  chat.bindConnection(Promise.resolve("owner"))
  document.body.append(chat.root)
  chat.open("")
  choose(1)
  const pending = input()
  chat.hideDocument()
  expect(input()).toBe(pending)
  returnFiles(pending, note)
  await vi.waitFor(() => expect(document.querySelector(".file-preview")).toBeTruthy())
  choose(1)
  chat.leaveForeground()
  expect(input()).not.toBe(pending)
  returnFiles(pending, png)
  expect(document.querySelector(".previews img")).toBeNull()
  expect(document.querySelector(".file-preview")).toBeTruthy()
})

it("keeps the image-only boundary in subagents, with the privacy notice in all languages", async () => {
  const { composer, draft } = setup()
  composer.bindSession("A", "one", true)
  ios.mockReturnValue(true)
  for (const lang of Object.keys(languages)) {
    await applyLanguage(lang)
    attach()
    const buttons = document.querySelectorAll<HTMLButtonElement>(".attachment-choice > button")
    expect(buttons[0].textContent).toContain(tr("相册"))
    expect(buttons[1].textContent).toContain(tr("拍照"))
    expect(buttons[1].textContent).toContain(tr("生成最长边不超过 2560 像素的静态图片，移除原始元数据。"))
    expect(buttons[2].textContent).toContain(tr("原图"))
    expect(buttons[2].textContent).toContain(tr("保留所选文件的原始内容和元数据，可能包含拍摄地点。"))
    buttons[2].click()
    expect(input().accept).toContain("image/png")
  }
  returnFiles(input(), note)
  await vi.waitFor(() => expect(draft.problem).toContain("PNG"))
  expect(draft.files).toEqual([])
})

it.each([false, true])("keeps desktop and external Agent on their existing picker (%s)", session => {
  mobile.mockReturnValue(!session)
  setup(session)
  const click = vi.spyOn(input(), "click")
  attach()
  expect(document.querySelector(".attachment-choice")).toBeNull()
  expect(click).toHaveBeenCalledOnce()
})
