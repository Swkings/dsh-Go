// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import type { Card } from "../../bindings/github.com/Swkings/dsh-Go/internal/tavern/models"
import { applyLanguage, languages, tr } from "../i18n"
import { modal } from "../ui"
import { packDraft } from "./tavernPackDraft"

const service = vi.hoisted(() => ({
  TavernPackDraftSources: vi.fn(),
  TavernPackAuthorDrafts: vi.fn(),
  TavernPackDraftMedia: vi.fn(),
  TavernPreviewPackDraft: vi.fn(),
  TavernExportPackDraft: vi.fn(),
}))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)
vi.mock("../api", () => ({ api: {} }))

const images = [
  { id: "private-icon", kind: "icon", format: "jpg", size: 401, uri: "embeded://private-path" },
  { id: "private-landscape", kind: "background", format: "png", size: 303 },
  { id: "private-emotion", kind: "emotion", format: "png", size: 201 },
  { id: "private-other", kind: "other", format: "png", size: 902 },
]
const draft = {
  id: "private-draft",
  revision: 7,
  changes: 1,
  updatedAt: 1000,
  hasDefinition: false,
  multiple: true,
  canSaveCard: true,
  changeOptions: [{ kind: "definition", operation: "remove", dependsOn: null }],
}
const result = { previewId: "private-preview", resources: 0, entries: 0, hasDefinition: true, issues: null }
let dialog: HTMLDialogElement
const q = <T extends HTMLElement = HTMLButtonElement>(selector: string) => dialog.querySelector<T>(selector)!
const load = () => q(".tavern-pack-draft-media-load")
const choices = () => dialog.querySelectorAll<HTMLInputElement>(".tavern-pack-draft-media")
const preview = () => q(".tavern-pack-draft-preview")
const save = () => q(".tavern-pack-draft-save")
const findings = () => q(".tavern-pack-draft-findings")
const tick = () => vi.advanceTimersByTimeAsync(0)
function select(value: string | number) {
  const input = q<HTMLSelectElement>(
    typeof value === "number" ? ".tavern-pack-draft-source" : ".tavern-pack-draft-mode",
  )
  if (typeof value === "number") input.selectedIndex = value
  else input.value = value
  input.dispatchEvent(new Event("change"))
}
async function open() {
  dialog = modal("Export")
  dialog.showModal = () => {
    dialog.open = true
  }
  packDraft(dialog, { id: "host", name: "Harbour" } as Card, vi.fn())
  await tick()
}
beforeEach(() => {
  vi.useFakeTimers()
  service.TavernPackDraftSources.mockResolvedValue([{ id: "private-book", name: "Atlas", entries: 9 }])
  service.TavernPackAuthorDrafts.mockResolvedValue([draft])
  service.TavernPackDraftMedia.mockResolvedValue(images)
  service.TavernPreviewPackDraft.mockResolvedValue(result)
  service.TavernExportPackDraft.mockResolvedValue(true)
})
afterEach(() => {
  document.body.replaceChildren()
  vi.useRealTimers()
  vi.resetAllMocks()
})

it("inspects only on request, lists anonymous image metadata, and binds export to the confirmed selection", async () => {
  await open()
  expect(service.TavernPackDraftMedia).not.toHaveBeenCalled()
  preview().click()
  await tick()
  expect(save().disabled).toBe(false)
  expect(service.TavernPreviewPackDraft.mock.lastCall![0]).not.toHaveProperty("mediaIds")
  load().click()
  expect(save().disabled).toBe(true)
  expect(preview().disabled).toBe(true)
  await tick()
  expect(service.TavernPackDraftMedia).toHaveBeenCalledExactlyOnceWith("host", "", 0)
  expect([...choices()].map(c => c.checked)).toEqual([false, false, false, false])
  expect(dialog.textContent).toContain("图片 1 · 头像 · JPEG · 401 字节")
  expect(dialog.textContent).toContain("图片 2 · 背景图 · PNG · 303 字节")
  expect(dialog.querySelector("img,a,video,iframe")).toBeNull()
  expect(dialog.innerHTML).not.toMatch(/private-|embeded:/)
  choices()[2].click()
  choices()[0].click()
  q(".tavern-pack-draft-book").click()
  service.TavernPreviewPackDraft.mockResolvedValueOnce({
    ...result,
    resources: 3,
    media: 2,
    entries: 9,
    issues: ["private-issue"],
  })
  preview().click()
  await tick()
  const request = service.TavernPreviewPackDraft.mock.lastCall![0]
  expect(request).toMatchObject({ mediaIds: [images[0].id, images[2].id], bookIds: ["private-book"] })
  expect(findings().textContent).toContain("随包导出 2 张图片 · 602 字节")
  expect(findings().textContent).toContain("世界书 1 本 · 条目 9 条")
  expect(findings().textContent).toContain("请确认有权分享所选图片")
  expect(dialog.innerHTML).not.toContain("private-")
  expect(service.TavernExportPackDraft).not.toHaveBeenCalled()
  save().click()
  await tick()
  expect(service.TavernExportPackDraft).toHaveBeenCalledExactlyOnceWith(request, result.previewId)
})

it("supports image-only exports and independent draft changes without granting Save As", async () => {
  await open()
  select(1)
  expect(preview().closest("[hidden]")).not.toBeNull()
  expect(load().closest("[hidden]")).toBeNull()
  load().click()
  await tick()
  expect(service.TavernPackDraftMedia).toHaveBeenCalledWith("host", draft.id, draft.revision)
  expect(preview().disabled).toBe(true)
  choices()[0].click()
  service.TavernPreviewPackDraft.mockResolvedValueOnce({ ...result, media: 1, resources: 1, hasDefinition: false })
  preview().click()
  await tick()
  expect(findings().textContent).toContain("仅包含图片")
  expect(save().disabled).toBe(false)
  select("base")
  expect(q(".tavern-author-save-card")).toBeNull()
  expect(save().disabled).toBe(true)
  expect(choices()[0].checked).toBe(true)
  service.TavernPreviewPackDraft.mockResolvedValueOnce({ ...result, appliedChanges: 0, media: 1, resources: 1 })
  preview().click()
  await tick()
  expect(service.TavernPreviewPackDraft.mock.lastCall![0]).toMatchObject({
    draftId: draft.id,
    draftRevision: 7,
    selectChanges: true,
    changeNumbers: [],
    mediaIds: [images[0].id],
  })
  expect(save().disabled).toBe(false)
  load().click()
  expect(save().disabled).toBe(true)
  await tick()
  expect(choices()[0].checked).toBe(false)
})

it("rejects delayed media after switching away and back, and stale previews after unchecking", async () => {
  let loaded!: (value: object) => void
  service.TavernPackDraftMedia.mockReturnValueOnce(
    new Promise(resolve => {
      loaded = resolve
    }),
  )
  await open()
  load().click()
  select(1)
  select(0)
  loaded(images)
  await tick()
  expect(choices()).toHaveLength(0)
  load().click()
  await tick()
  choices()[0].click()
  let finish!: (value: object) => void
  service.TavernPreviewPackDraft.mockReturnValueOnce(
    new Promise(resolve => {
      finish = resolve
    }),
  )
  preview().click()
  choices()[0].click()
  finish({ ...result, resources: 1, media: 1 })
  await tick()
  expect(save().disabled).toBe(true)
  expect(findings().textContent).toBe("")
  preview().click()
  await tick()
  expect(service.TavernPreviewPackDraft.mock.lastCall![0]).not.toHaveProperty("mediaIds")
  select(1)
  expect(choices()).toHaveLength(0)
  expect(save().disabled).toBe(true)
})

it("does not silently export when image acknowledgement is missing, extra or inconsistent", async () => {
  await open()
  load().click()
  await tick()
  service.TavernPreviewPackDraft.mockResolvedValueOnce({ ...result, media: 1, resources: 1 })
    .mockResolvedValueOnce(result)
    .mockResolvedValueOnce({ ...result, media: 1, resources: 2 })
    .mockRejectedValueOnce(new Error("tavern/pack-draft-media"))
  for (let i = 0; i < 4; i++) {
    if (i === 1) choices()[0].click()
    preview().click()
    await tick()
    expect(dialog.textContent).toContain("无法核对所选图片")
    expect(save().disabled).toBe(true)
    save().click()
  }
  expect(service.TavernExportPackDraft).not.toHaveBeenCalled()
})

it("hides malformed media labels, paths and native errors and never requests external resources", async () => {
  service.TavernPackDraftMedia.mockRejectedValueOnce(new Error("private-path"))
    .mockResolvedValueOnce([images[0], { ...images[1], format: "private-format" }])
    .mockResolvedValueOnce([images[1], images[1]])
    .mockResolvedValueOnce([])
  await open()
  for (let n = 0; n < 4; n++) {
    load().click()
    await tick()
    expect(choices()).toHaveLength(0)
    expect(dialog.innerHTML).not.toContain("private-")
  }
  expect(dialog.textContent).toContain("此来源没有可导出的内嵌图片")
  expect(preview().disabled).toBe(false)
})

it("localizes image labels and the sharing notice in every language", async () => {
  service.TavernPreviewPackDraft.mockResolvedValue({ ...result, media: 1, resources: 1 })
  try {
    for (const code of Object.keys(languages)) {
      await applyLanguage(code)
      await open()
      expect(load().textContent).toBe(tr("检查可用媒体"))
      load().click()
      await tick()
      expect(dialog.textContent).toContain(tr("背景图"))
      choices()[1].click()
      preview().click()
      await tick()
      expect(findings().textContent).toContain(tr("原图可能包含个人信息。请确认有权分享所选图片，再导出玩法包。"))
      if (code !== "zh") expect(dialog.textContent).not.toMatch(/背景图|随包导出|检查可用媒体/)
      dialog.remove()
    }
  } finally {
    await applyLanguage("zh")
  }
})
