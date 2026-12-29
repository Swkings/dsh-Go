// @vitest-environment jsdom
import { afterEach, beforeEach, expect, test, vi } from "vitest"
import { agent } from "../api"
import { applyLanguage, tr } from "../i18n"
import { agentChat } from "./agentChat"

vi.mock("../api", () => ({ api: {}, agent: vi.fn() }))
const call = vi.mocked(agent)
const note = new File(["note"], "report.txt")
// Same 2 × 3 PNG as runtime/tests/agent-host-images.test.mjs.
const png = "iVBORw0KGgoAAAANSUhEUgAAAAIAAAADCAYAAAC56t6BAAAAFklEQVR4nGP8z8Dwn4GBgYGJAQrgDAAxOwIE7x6DkQAAAABJRU5ErkJggg=="
const image = new File([Uint8Array.from(atob(png), c => c.charCodeAt(0))], "picture.bin")
const limits = {
  mediaTypes: ["image/png", "image/jpeg"],
  maxImageBytes: 2097152,
  maxImagesPerMessage: 1,
  maxMessageImageBytes: 2097152,
  maxImageDimension: 2000,
  maxImagePixels: 4000000,
}
const decode = vi.fn()
const bound = { key: "codex/one", instanceId: "one", fileScope: "local" }
const stage = "agent-file-stage",
  submit = "agent-file-submit",
  cancel = "agent-file-cancel"
const ops = () => call.mock.calls.map(([op]) => op)

function mount(session: Record<string, unknown> = {}, peer?: string) {
  const root = document.createElement("main")
  document.body.append(root)
  const chat = agentChat(
    root,
    {
      ...bound,
      backendId: "codex",
      events: [],
      cwd: "/private",
      capabilities: { fileUploads: 1 },
      ...session,
    },
    vi.fn(),
    { agent, onAgent: vi.fn(), peer },
    { backends: [], handoff: vi.fn(), draft: "" },
  )
  const form = root.querySelector("form")!
  const text = form.querySelector("textarea")!
  const input = form.querySelector<HTMLInputElement>('input[type="file"]')!
  const send = form.querySelector<HTMLButtonElement>('button[type="submit"]')!
  const problem = root.querySelector(".problem")!
  const pick = async (kind: "paste" | "drop" | "change", ...files: File[]) => {
    const event = new Event(kind, { bubbles: true, cancelable: true })
    if (kind === "change") {
      Object.defineProperty(input, "files", { value: files, configurable: true })
      input.dispatchEvent(event)
    } else {
      Object.defineProperty(event, kind === "drop" ? "dataTransfer" : "clipboardData", {
        value: { files, types: ["Files"] },
      })
      ;(kind === "drop" ? form : text).dispatchEvent(event)
    }
    await vi.waitFor(() =>
      expect(form.querySelector<HTMLButtonElement>(".compose-bar button")!.disabled).toBe(false),
    )
  }
  function edit(msg: string) {
    text.value = msg
    text.dispatchEvent(new Event("input"))
  }
  return { root, form, text, input, send, problem, chat, pick, edit }
}

beforeEach(() => {
  vi.stubGlobal("createImageBitmap", decode.mockResolvedValue({ width: 2, height: 3, close: vi.fn() }))
})

afterEach(async () => {
  vi.unstubAllGlobals()
  vi.resetAllMocks()
  document.body.replaceChildren()
  await applyLanguage("zh")
})

test("本机明确发送前不上传。选择、粘贴与拖放均保留草稿，不能读图时按普通文件发送", async () => {
  const { root, send, pick, input, edit, form } = mount({ activeTurn: { turnToken: 1 } })
  expect(input.accept).toBe("")
  await pick("change", image)
  await pick("paste", note)
  await pick("drop", new File(["x"], "extra.txt"))
  expect(form.querySelectorAll(".file-preview")).toHaveLength(3)
  expect(form.querySelectorAll("img")).toHaveLength(0)
  expect(form.textContent).toContain("取消上传不会删除")
  form.querySelector<HTMLButtonElement>('button[aria-label="移除 extra.txt"]')!.click()
  edit("compare")
  expect(call).not.toHaveBeenCalled()
  call
    .mockResolvedValueOnce({ complete: true })
    .mockResolvedValueOnce({ complete: true })
    .mockResolvedValueOnce({ accepted: true })
  send.click()
  await vi.waitFor(() => expect(form.querySelectorAll(".file-preview")).toHaveLength(0))
  const clientMessageId = call.mock.calls[0][1]!.clientMessageId
  expect(clientMessageId).toBeTruthy()
  const context = { ...bound, clientMessageId }
  expect(call.mock.calls).toEqual([
    [stage, { ...context, index: 0, name: image.name, size: image.size, offset: 0, data: png }],
    [stage, { ...context, index: 1, name: note.name, size: 4, offset: 0, data: "bm90ZQ==" }],
    [submit, { ...context, text: "compare", placement: "followup", count: 2, images: undefined }],
  ])
  expect(root.querySelector<HTMLDivElement>(".agent-file-actions")!.hidden).toBe(true)
})

test("原始字节按 2 MiB 分片，混发的内联图片只进入最后发送请求", async () => {
  const { send, pick } = mount({ capabilities: { fileUploads: 1, images: limits } })
  const size = 2 * 1024 * 1024
  await pick("drop", new File([new Uint8Array(size), "x"], "file"), image)
  call
    .mockResolvedValueOnce({ complete: false })
    .mockResolvedValueOnce({ complete: true })
    .mockResolvedValueOnce({ accepted: true })
  send.click()
  await vi.waitFor(() => expect(ops()).toEqual([stage, stage, submit]))
  const [first, second, last] = call.mock.calls.map(([, args]) => args!)
  expect((first.data as string).length).toBe(4 * Math.ceil(size / 3))
  expect(second).toMatchObject({ index: 0, offset: size, data: "eA==" })
  expect(last).toMatchObject({
    text: "",
    placement: "turn",
    count: 1,
    images: [{ name: image.name, mediaType: "image/png", base64: png }],
  })
})

test("混发时图片张数和解码先于文件暂存，出错时完整保留草稿", async () => {
  const { form, pick, edit, send, text, problem } = mount({ capabilities: { fileUploads: 1, images: limits } })
  await pick("drop", note, image, image)
  edit("keep")
  send.click()
  await vi.waitFor(() => expect(problem.textContent).toContain("最多发送 1 张图片"))
  expect(decode).not.toHaveBeenCalled()
  expect(form.querySelectorAll("img")).toHaveLength(2)
  form.querySelector<HTMLButtonElement>('button[aria-label="移除 picture.bin"]')!.click()
  decode.mockRejectedValueOnce(new Error("private-decoder-error"))
  send.click()
  await vi.waitFor(() => expect(problem.textContent).toContain("无法读取图片"))
  expect(problem.textContent).not.toContain("private-decoder-error")
  expect(text.value).toBe("keep")
  expect(form.querySelectorAll("img")).toHaveLength(1)
  expect(form.querySelectorAll(".file-preview")).toHaveLength(1)
  expect(call).not.toHaveBeenCalled()
})

test.each([true, false])("图片提交回执不确定时原样重试，普通文件混发=%s", async mixed => {
  const { chat, pick, edit, send, text, problem } = mount({ capabilities: { fileUploads: 1, images: limits } })
  await pick("paste", ...(mixed ? [image, note] : [image]))
  edit("retry")
  if (mixed) call.mockResolvedValueOnce({ complete: true })
  call.mockRejectedValueOnce(new Error("submission-unknown")).mockResolvedValueOnce({ accepted: true })
  send.click()
  await vi.waitFor(() => expect(problem.textContent).not.toBe(""))
  expect(text.value).toBe("retry")
  chat.apply({ instanceId: "one", activeTurn: { turnToken: 1 }, events: [] })
  send.click()
  await vi.waitFor(() => expect(text.value).toBe(""))
  expect(ops()).toEqual(mixed ? [stage, submit, submit] : ["submit", "submit"])
  expect(call.mock.calls.at(-1)).toEqual(call.mock.calls.at(-2))
  expect(decode).toHaveBeenCalledTimes(1)
})

test("离开会话后才完成的图片处理不会继续上传或发送", async () => {
  const { chat, pick, send, text } = mount({ capabilities: { fileUploads: 1, images: limits } })
  await pick("drop", image, note)
  send.click()
  chat.dispose()
  await vi.waitFor(() => expect(text.readOnly).toBe(false))
  expect(call).not.toHaveBeenCalled()
})

test("取消上传保留草稿，取消完成后仅显式重试使用原请求", async () => {
  const { form, text, pick, edit, send, problem } = mount()
  await pick("change", note)
  edit("retry")
  let finish!: (v: unknown) => void
  call.mockReturnValueOnce(new Promise(resolve => (finish = resolve))).mockResolvedValueOnce({ cancelled: true })
  send.click()
  await vi.waitFor(() => expect(ops()).toEqual([stage]))
  const button = form.querySelector<HTMLButtonElement>(".agent-file-actions button")!
  expect(button.hidden).toBe(false)
  button.click()
  finish({ complete: true })
  await vi.waitFor(() => expect(problem.textContent).toContain("已取消上传"))
  expect(text.value).toBe("retry")
  expect(ops()).toEqual([stage, cancel])
  call.mockResolvedValueOnce({ complete: true }).mockResolvedValueOnce({ accepted: true })
  send.click()
  await vi.waitFor(() => expect(text.value).toBe(""))
  expect(ops()).toEqual([stage, cancel, stage, submit])
  expect(new Set(call.mock.calls.map(([, args]) => args!.clientMessageId)).size).toBe(1)
})

test("坏上传回执、未确认发送和显式重试分别处理，绝不披露主机错误或盲目重传", async () => {
  const { pick, edit, send, problem, text } = mount()
  await pick("drop", note)
  edit("keep")
  call.mockResolvedValueOnce({ path: "private" }).mockResolvedValueOnce({ cancelled: true })
  send.click()
  await vi.waitFor(() => expect(problem.textContent).toContain("消息尚未发送"))
  expect(ops()).toEqual([stage, cancel])
  call.mockResolvedValueOnce({ complete: true }).mockResolvedValueOnce({ accepted: "yes", reason: "private" })
  send.click()
  await vi.waitFor(() => expect(problem.textContent).toContain("查询回执"))
  expect(problem.textContent).not.toContain("private")
  expect(text.value).toBe("keep")
  expect(ops()).toEqual([stage, cancel, stage, submit])
  call.mockResolvedValueOnce({ accepted: true })
  send.click()
  await vi.waitFor(() => expect(text.value).toBe(""))
  expect(ops()).toEqual([stage, cancel, stage, submit, submit])
  expect(call.mock.calls.at(-1)).toEqual(call.mock.calls.at(-2))
})

test("断开或离开会话后不在新连接上继续上传、清理或发送", async () => {
  const { chat, pick, send, text } = mount()
  await pick("change", note)
  let finish!: (v: unknown) => void
  call.mockReturnValueOnce(new Promise(resolve => (finish = resolve)))
  send.click()
  await vi.waitFor(() => expect(ops()).toEqual([stage]))
  chat.dispose()
  finish({ complete: true })
  await vi.waitFor(() => expect(text.readOnly).toBe(false))
  expect(ops()).toEqual([stage])
})

test("明确拒绝和修改文本都会换请求标识，主机未确认的私有报错不显示", async () => {
  const { pick, send, edit, problem } = mount()
  await pick("paste", note)
  call.mockResolvedValueOnce({ complete: true }).mockRejectedValueOnce(new Error("agent-file/refused"))
  send.click()
  await vi.waitFor(() => expect(problem.textContent).toContain("主机拒绝了这条消息"))
  call.mockResolvedValueOnce({ complete: true }).mockRejectedValueOnce(new Error("private-response"))
  send.click()
  await vi.waitFor(() => expect(problem.textContent).toContain("查询回执"))
  expect(problem.textContent).not.toContain("private-response")
  edit("changed")
  call.mockResolvedValueOnce({ complete: true }).mockResolvedValueOnce({ accepted: true })
  send.click()
  await vi.waitFor(() => expect(ops()).toEqual([stage, submit, stage, submit, stage, submit]))
  expect(new Set(call.mock.calls.map(([, args]) => args!.clientMessageId)).size).toBe(3)
})

test("配对电脑与旧主机不接受文件，原有图片路径不变", async () => {
  for (const [session, peer] of [
    [{ capabilities: { images: limits, fileUploads: 1 } }, "remote"],
    [{ capabilities: { images: limits } }, undefined],
    [{ capabilities: { images: limits, fileUploads: 1 }, fileScope: undefined }, undefined],
  ] as const) {
    const { chat, pick, input, send, problem } = mount(session, peer)
    expect(input.accept).toContain("image/png")
    await pick("paste", note)
    expect(problem.textContent).toContain("仅支持")
    expect(send.disabled).toBe(true)
    await pick("drop", image)
    call.mockResolvedValueOnce({ accepted: true })
    send.click()
    await vi.waitFor(() => expect(ops()).toEqual(["submit"]))
    expect(call.mock.calls[0][1]?.input).toMatchObject({ images: [{ name: image.name }] })
    call.mockClear()
    chat.dispose()
  }
})

test("历史中只显示末尾附件的文件名，按字面展示，不打开路径", () => {
  const { root } = mount({
    events: [
      {
        type: "user.message",
        id: "one",
        text: "review\n\nAttached file: /private/a.txt\nAttached file: C:\\private\\<a>.txt",
      },
    ],
  })
  const log = root.querySelector(".agent-log")!
  expect(log.querySelector("p")?.textContent).toBe("review")
  expect(Array.from(log.querySelectorAll(".file-preview span"), n => n.textContent)).toEqual(["a.txt", "<a>.txt"])
  expect(log.textContent).not.toContain("private")
  expect(log.querySelector("a,button")).toBeNull()
  expect(call).not.toHaveBeenCalled()
})

test("本机文件说明、取消与未确认提示覆盖六种语言", async () => {
  const labels = new Set<string>()
  for (const lang of ["zh", "en", "ja", "es", "ko", "ru"]) {
    await applyLanguage(lang)
    const { form, pick, send, problem, chat } = mount()
    await pick("change", note)
    const actions = form.querySelector(".agent-file-actions")!
    labels.add(actions.querySelector("small")!.textContent!)
    expect(actions.querySelector("button")?.textContent).toBe(tr("取消上传"))
    call.mockResolvedValueOnce({ complete: true }).mockRejectedValueOnce(new Error("private"))
    send.click()
    await vi.waitFor(() =>
      expect(problem.textContent).toBe(tr("主机未确认接收消息。请先核对会话，按原样重试可查询回执。")),
    )
    chat.dispose()
  }
  expect(labels.size).toBe(6)
})
