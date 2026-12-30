// @vitest-environment jsdom
import { beforeEach, expect, it, vi } from "vitest"
import { Chat } from "./chat"

const api = vi.hoisted(() => ({
  loadDrafts: vi.fn(),
  saveDrafts: vi.fn(),
  saveLastSession: vi.fn(),
  onChat: vi.fn(),
  watch: vi.fn(),
  unwatch: vi.fn(),
  inbox: vi.fn(async () => ({ items: [] })),
  promptConnection: vi.fn(),
  createNewChat: vi.fn(),
  sendWithFiles: vi.fn(),
  stagePromptFile: vi.fn(),
}))
const service = vi.hoisted(() => ({
  KeepSharedDocuments: vi.fn(),
  ReleaseSharedDocument: vi.fn(),
  StageSharedDocument: vi.fn(),
}))
vi.mock("./api", () => ({ api, subscribe: () => vi.fn() }))
vi.mock("../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)

const file = { handle: "shared", size: 200 << 20, name: "slides.pptx", type: "application/octet-stream" }
let chat: Chat
const find = <T extends HTMLElement = HTMLButtonElement>(selector: string) => chat.root.querySelector<T>(selector)!
const text = () => find<HTMLTextAreaElement>("textarea").value
beforeEach(() => {
  vi.resetAllMocks()
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
    },
  )
  api.loadDrafts.mockResolvedValue({ scope: "owner", texts: [{ id: "", text: "saved  " }] })
  api.promptConnection.mockResolvedValue("connection")
  api.createNewChat.mockResolvedValue({ sessionId: "chat" })
  service.KeepSharedDocuments.mockResolvedValue(undefined)
  service.ReleaseSharedDocument.mockResolvedValue(undefined)
  service.StageSharedDocument.mockResolvedValue("receipt")
  chat = new Chat(vi.fn(), vi.fn(), vi.fn())
  chat.bindConnection(Promise.resolve("owner"))
  document.body.replaceChildren(chat.root)
  chat.bindDrafts(true)
})

it("keeps the selected document and saved whitespace until a confirmed manual send", async () => {
  expect(await chat.appendSharedText("caption", () => true, [], [file])).toBe("")
  expect(text()).toBe("saved  \n\ncaption")
  expect(find(".file-preview").textContent).toContain(file.name)
  expect(service.KeepSharedDocuments).toHaveBeenCalledExactlyOnceWith(["shared"])
  expect(api.createNewChat).not.toHaveBeenCalled()
  expect(service.StageSharedDocument).not.toHaveBeenCalled()
  expect(api.sendWithFiles).not.toHaveBeenCalled()
  await chat.flushDrafts()
  expect(api.saveDrafts.mock.calls).toEqual([["owner", [{ id: "", text: "saved  \n\ncaption" }]]])
  const send = find("button[type=submit]")
  service.StageSharedDocument.mockRejectedValueOnce(new Error("dsh/file-too-large"))
  send.click()
  await vi.waitFor(() => expect(find(".composer .problem").textContent).toContain("传输上限"))
  expect(find(".file-preview")).toBeTruthy()
  expect(service.ReleaseSharedDocument).not.toHaveBeenCalled()
  expect(api.sendWithFiles).not.toHaveBeenCalled()
  api.sendWithFiles.mockRejectedValueOnce(new Error("lost"))
  send.click()
  await vi.waitFor(() => expect(find(".composer .problem").textContent).toContain("lost"))
  expect(service.ReleaseSharedDocument).not.toHaveBeenCalled()
  expect(service.StageSharedDocument.mock.calls).toEqual([
    ["connection", "chat", "shared"],
    ["connection", "chat", "shared"],
  ])
  expect(api.stagePromptFile).not.toHaveBeenCalled()
  send.click()
  await vi.waitFor(() => expect(find(".file-preview")).toBeNull())
  expect(service.StageSharedDocument).toHaveBeenCalledTimes(2)
  expect(api.sendWithFiles).toHaveBeenCalledTimes(2)
  expect(api.sendWithFiles.mock.calls[0]).toEqual([
    "connection",
    "chat",
    "saved  \n\ncaption",
    expect.any(String),
    [],
    ["receipt"],
  ])
  expect(api.sendWithFiles.mock.calls[1]).toEqual(api.sendWithFiles.mock.calls[0])
  expect(service.ReleaseSharedDocument).toHaveBeenCalledExactlyOnceWith("shared")
})

it.each(["remove", "reset", "chat deletion"])("releases a held document on %s", async action => {
  expect(await chat.appendSharedText("", () => true, [], [file])).toBe("")
  if (action === "remove") {
    find(".file-preview button").click()
    expect(text()).toBe("saved  ")
  } else if (action === "reset") chat.reset()
  else chat.remove("")
  expect(service.ReleaseSharedDocument).toHaveBeenCalledExactlyOnceWith("shared")
  expect(api.createNewChat).not.toHaveBeenCalled()
  expect(service.StageSharedDocument).not.toHaveBeenCalled()
})

it("checks capacity before adopting handles and drops a claim that completes after cancellation", async () => {
  expect(await chat.appendSharedText("skip", () => true, [], [file, file, file])).toContain("400")
  expect(service.KeepSharedDocuments).not.toHaveBeenCalled()
  let current = true
  service.KeepSharedDocuments.mockImplementationOnce(async () => {
    current = false
  })
  expect(await chat.appendSharedText("skip", () => current, [], [file])).not.toBe("")
  expect(text()).toBe("saved  ")
  expect(service.ReleaseSharedDocument).toHaveBeenCalledExactlyOnceWith("shared")
  expect(find(".file-preview")).toBeNull()
})

it("counts re-encoded photos and files together, then sends only after a manual click", async () => {
  const photos = [{ name: "image-1.png", mediaType: "image/png", data: "iVBORw==" }]
  const other = { ...file, handle: "other" }
  expect(await chat.appendSharedText("over", () => true, photos, [file, other])).toContain("400 MiB")
  expect(service.KeepSharedDocuments).not.toHaveBeenCalled()
  expect(text()).toBe("saved  ")
  const note = new File(["ok"], "example.txt")
  expect(await chat.appendSharedText("caption", () => true, photos, [note, file])).toBe("")
  expect(service.KeepSharedDocuments).toHaveBeenCalledExactlyOnceWith(["shared"])
  expect(api.createNewChat).not.toHaveBeenCalled()
  expect(service.StageSharedDocument).not.toHaveBeenCalled()
  expect(api.stagePromptFile).not.toHaveBeenCalled()
  api.stagePromptFile.mockResolvedValue("small")
  find("button[type=submit]").click()
  await vi.waitFor(() => expect(service.ReleaseSharedDocument).toHaveBeenCalledExactlyOnceWith("shared"))
  expect(api.sendWithFiles).toHaveBeenCalledExactlyOnceWith(
    "connection",
    "chat",
    "saved  \n\ncaption",
    expect.any(String),
    photos,
    ["small", "receipt"],
  )
})
