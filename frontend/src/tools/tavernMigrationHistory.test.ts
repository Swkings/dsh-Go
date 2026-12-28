// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import { modal } from "../ui"
import { migrateTavern } from "./tavernMigration"

const service = vi.hoisted(() => ({
  TavernPreviewMigration: vi.fn(),
  TavernConfirmMigration: vi.fn(),
  TavernConfirmMigrationBindings: vi.fn(),
  TavernConfirmMigrationWithHistory: vi.fn(),
}))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)
vi.mock("@wailsio/runtime", () => ({ System: { IsMobile: () => false } }))
vi.mock("../api", () => ({ api: {} }))

const preview = {
  id: "private-preview",
  version: 5,
  drafts: 3,
  bookDrafts: 1,
  selectableDrafts: 2,
  bindings: 1,
  enabledBindings: 1,
  cards: 0,
  chats: 0,
  messages: 0,
  books: 0,
  alternatives: 0,
  skipped: 0,
  presets: 0,
  personas: 0,
  globals: 0,
}
const reload = vi.fn(async () => {})
let dialog: HTMLDialogElement
const check = () => dialog.querySelector<HTMLInputElement>(".tavern-migration-history")!
const confirm = () => dialog.querySelector<HTMLButtonElement>("button.primary")!
const select = async () => {
  dialog.querySelector<HTMLButtonElement>("fieldset button")!.click()
  await vi.advanceTimersByTimeAsync(0)
}

beforeEach(() => {
  vi.useFakeTimers()
  service.TavernPreviewMigration.mockResolvedValue(preview)
  const notice = document.createElement("div")
  notice.id = "notice"
  document.body.replaceChildren(notice)
  dialog = modal("Migration")
  dialog.showModal = () => {
    dialog.open = true
  }
  dialog.close = () => {
    dialog.open = false
  }
  migrateTavern(dialog, reload)
})
afterEach(() => {
  document.body.replaceChildren()
  vi.useRealTimers()
  vi.resetAllMocks()
})

it.each([false, true])("keeps history consent independent from enabling old bindings (%s)", async enable => {
  await select()
  expect(check().checked).toBe(false)
  expect(dialog.textContent).toContain("保留 2 份角色草稿的变更历史")
  expect(dialog.textContent).toContain("已删除或修改前的私密信息")
  expect(dialog.textContent).toContain("同一修订导入后不能补录历史")
  expect(dialog.innerHTML).not.toContain("private-preview")
  if (enable)
    dialog.querySelector<HTMLInputElement>("input[type=checkbox]:not(.tavern-migration-history)")!.click()
  check().click()
  confirm().click()
  await vi.advanceTimersByTimeAsync(0)
  expect(service.TavernConfirmMigrationWithHistory).toHaveBeenCalledExactlyOnceWith(preview.id, enable, true)
  expect(service.TavernConfirmMigration).not.toHaveBeenCalled()
  expect(service.TavernConfirmMigrationBindings).not.toHaveBeenCalled()
  expect(reload).toHaveBeenCalledOnce()
})

it("discards old checks and confirmation handles when the source changes", async () => {
  await select()
  check().click()
  const previous = confirm()
  service.TavernPreviewMigration.mockResolvedValueOnce({ ...preview, id: "second" })
  await select()
  expect(check().checked).toBe(false)
  previous.click()
  await vi.advanceTimersByTimeAsync(0)
  expect(service.TavernConfirmMigrationWithHistory).not.toHaveBeenCalled()
  confirm().click()
  await vi.advanceTimersByTimeAsync(0)
  expect(service.TavernConfirmMigration).toHaveBeenCalledExactlyOnceWith("second")
})

it("does not retry without history or echo a failed import, and hides the control without eligible revisions", async () => {
  await select()
  check().click()
  service.TavernConfirmMigrationWithHistory.mockRejectedValueOnce(new Error("private-history text"))
  confirm().click()
  await vi.advanceTimersByTimeAsync(0)
  expect(dialog.open).toBe(true)
  expect(dialog.innerHTML).not.toContain("private-history")
  expect(check()).toBeNull()
  expect(service.TavernConfirmMigration).not.toHaveBeenCalled()
  service.TavernPreviewMigration.mockResolvedValueOnce({ ...preview, selectableDrafts: 0 })
  await select()
  expect(check()).toBeNull()
})
