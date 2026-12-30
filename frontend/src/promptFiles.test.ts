// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from "vitest"
import type { ChatEvent, Image } from "./api"
import { Chat } from "./chat"
import { addFiles, sendFiles, type PendingFile } from "./promptFiles"

const api = vi.hoisted(() => ({
  stagePromptFile: vi.fn(),
  discardPromptFile: vi.fn(),
  promptConnection: vi.fn(),
  sendWithFiles: vi.fn(),
  send: vi.fn(),
  onChat: vi.fn(),
  watch: vi.fn(),
  inbox: vi.fn(async () => ({ items: [] })),
  createNewChat: vi.fn(),
}))
vi.mock("./api", () => ({ api, subscribe: () => vi.fn(), rpc: async () => null }))
vi.mock("../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => ({}))

const MiB = 1024 * 1024
const note = new File(["brief"], "brief.txt", { type: "image/png" })
const png = new File([new Uint8Array([137, 80, 78, 71, 13, 10, 26, 10])], "image.bin")
const list = (...files: File[]) => files as unknown as FileList

function sized(file: File, size: number) {
  return Object.defineProperty(new File([file], file.name), "size", { value: size })
}

beforeEach(() => {
  vi.resetAllMocks()
  api.promptConnection.mockResolvedValue("a")
  api.stagePromptFile.mockResolvedValue("receipt")
})

describe("选择会话附件", () => {
  it("按实际文件头识别图片，保留其他可用附件，子会话仅接受图片", async () => {
    const images: Image[] = []
    const files: PendingFile[] = []
    const result = await addFiles(list(note, new File([], "empty"), png), images, files, true)
    expect(result).toContain("空文件")
    expect(images).toEqual([{ name: png.name, mediaType: "image/png", data: "iVBORw0KGgo=" }])
    expect(files).toEqual([{ file: note }])
    expect(await addFiles(list(note), images, files, false)).toContain("仅支持")
    expect(files).toHaveLength(1)
    expect(api.stagePromptFile).not.toHaveBeenCalled()
  })

  it("逐次累计数量和字节数，图片计入总额", async () => {
    const images: Image[] = []
    const files: PendingFile[] = []
    for (const item of [sized(note, 200 * MiB + 1), sized(png, 20 * MiB + 1)])
      expect(await addFiles(list(item), images, files, true)).toContain("MiB")
    const full = sized(note, 200 * MiB)
    expect(await addFiles(list(full, png), images, files, true)).toBe("")
    expect(await addFiles(list(full), images, files, true)).toContain("400 MiB")
    expect(await addFiles(list(sized(note, 200 * MiB - png.size)), images, files, true)).toBe("")
    expect(files).toHaveLength(2)
    files.length = 0
    expect(await addFiles(list(...Array(9).fill(note)), images, files, true)).toContain("9")
    expect(files).toHaveLength(8)
  })
})

describe("文件暂存", () => {
  const big = new File([new Uint8Array(MiB), "z"], "big.txt")

  it("分块传输，在所有回执就绪后只入队一次", async () => {
    api.stagePromptFile.mockResolvedValueOnce("").mockResolvedValueOnce("first")
    await sendFiles("a", "session", "", "request", [], [{ file: big }, { file: note }])
    const [first, last, second] = api.stagePromptFile.mock.calls
    expect(first.slice(0, 2)).toEqual(["a", "session"])
    expect(first[2]).toMatchObject({ name: big.name, size: MiB + 1, offset: 0, upload: "request-0" })
    expect(atob(first[2].data)).toHaveLength(MiB)
    expect(last[2]).toMatchObject({ data: "eg==", offset: MiB, upload: "request-0" })
    expect(second[2].upload).toBe("request-1")
    expect(api.sendWithFiles).toHaveBeenCalledExactlyOnceWith(
      "a",
      "session",
      "",
      "request",
      [],
      ["first", "receipt"],
    )
  })

  it.each(["dsh/file-unknown", ""])("分块失败或缺少回执保留草稿且不入队 %s", async failure => {
    api.stagePromptFile.mockResolvedValueOnce("")
    if (failure) api.stagePromptFile.mockRejectedValueOnce(new Error(failure))
    else api.stagePromptFile.mockResolvedValueOnce("")
    const item = { file: big }
    await expect(sendFiles("a", "s", "", "request", [], [item])).rejects.toThrow("消息尚未发送")
    expect(api.discardPromptFile).toHaveBeenCalledExactlyOnceWith("request-0")
    expect(api.sendWithFiles).not.toHaveBeenCalled()
    expect(item).not.toHaveProperty("staged")
  })

  it("仅同一连接、会话和原请求可复用回执", async () => {
    api.sendWithFiles.mockRejectedValueOnce(new Error("lost"))
    const files = [{ file: note }]
    await expect(sendFiles("a", "s", "text", "request", [], files)).rejects.toThrow("lost")
    await sendFiles("a", "s", "text", "request", [], files)
    expect(api.stagePromptFile).toHaveBeenCalledTimes(1)
    await sendFiles("a", "s", "edit", "edited", [], files)
    await sendFiles("b", "s", "edit", "edited", [], files)
    await sendFiles("b", "t", "edit", "edited", [], files)
    expect(api.stagePromptFile).toHaveBeenCalledTimes(4)
  })
})

async function compose() {
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
    },
  )
  let emit!: (event: ChatEvent) => void
  api.onChat.mockImplementation(fn => {
    emit = fn
  })
  const chat = new Chat(vi.fn(), vi.fn(), vi.fn())
  chat.bindConnection(Promise.resolve("owner"))
  document.body.replaceChildren(chat.root)
  chat.open("s")
  emit({ type: "snapshot", sessionId: "s", scope: "scope", messages: [] })
  const picker = chat.root.querySelector<HTMLInputElement>(".composer input[type=file]")!
  Object.defineProperty(picker, "files", { value: list(png, note) })
  picker.dispatchEvent(new Event("change"))
  await vi.waitFor(() => expect(chat.root.querySelector(".file-preview")?.textContent).toContain(note.name))
  expect(chat.root.querySelector(".previews img")).toBeTruthy()
  expect(api.stagePromptFile).not.toHaveBeenCalled()
  return { chat, form: picker.form! }
}

it("手动发送才上传，结果未知保留预览，重试使用原请求 ID", async () => {
  api.sendWithFiles.mockRejectedValueOnce(new Error("lost"))
  const { chat, form } = await compose()
  form.requestSubmit()
  expect(form.textContent).toContain("正在发送附件")
  await vi.waitFor(() => expect(chat.root.querySelector(".problem")?.textContent).toContain("lost"))
  expect(chat.hasDrafts).toBe(true)
  const request = api.sendWithFiles.mock.calls[0]
  expect(request).toEqual([
    "a",
    "s",
    "",
    expect.any(String),
    [expect.objectContaining({ name: png.name })],
    ["receipt"],
  ])
  form.requestSubmit()
  await vi.waitFor(() => expect(chat.hasDrafts).toBe(false))
  expect(api.sendWithFiles.mock.calls[1]).toEqual(request)
  expect(api.stagePromptFile).toHaveBeenCalledTimes(1)
  expect(api.send).not.toHaveBeenCalled()
  expect(form.querySelector(".previews")?.childElementCount).toBe(0)
})

it("获取上传目标时重置会话，不给新连接发送旧草稿", async () => {
  const { chat, form } = await compose()
  form.requestSubmit()
  expect(api.promptConnection).toHaveBeenCalledOnce()
  chat.reset()
  await new Promise(resolve => setTimeout(resolve, 10))
  expect(api.stagePromptFile).not.toHaveBeenCalled()
  expect(api.sendWithFiles).not.toHaveBeenCalled()
  expect(api.send).not.toHaveBeenCalled()
})
