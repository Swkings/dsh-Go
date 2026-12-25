// @vitest-environment jsdom
import { afterEach, beforeAll, expect, test, vi } from "vitest"
import { modal } from "../ui"
import { editPersonaLibrary, editPrompts } from "./tavernPrompts"

const service = vi.hoisted(() => ({
  TavernPersonas: vi.fn(),
  TavernSavePersona: vi.fn(),
  TavernDeletePersona: vi.fn(),
  TavernSetDefaultPersona: vi.fn(),
  TavernPrompts: vi.fn(),
  TavernSetPrompts: vi.fn(),
}))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)
vi.mock("../api", () => ({ api: {} }))

beforeAll(() => {
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
})
afterEach(() => {
  document.body.replaceChildren()
  vi.resetAllMocks()
})

const person = { id: "A", name: "Mina", description: "Lighthouse keeper", descriptionPosition: 3 }
const library = { personas: [person], defaultPersonaId: "A" }
const empty = { personas: [], defaultPersonaId: "" }
const changed = vi.fn()

function click(dialog: HTMLDialogElement, label: string) {
  const b = [...dialog.querySelectorAll("button")].find(b => !b.hidden && b.textContent === label)
  if (!b) throw new Error(label)
  b.click()
}
function input(dialog: HTMLDialogElement, selector: string, text: string) {
  const el = dialog.querySelector<HTMLInputElement>(selector)!
  el.value = text
  el.dispatchEvent(new Event("input"))
}
async function ready(dialog: HTMLDialogElement) {
  await vi.waitFor(() => expect(dialog.querySelector("fieldset")!.disabled).toBe(false))
}

test("create, update and select the default only after reloading the library", async () => {
  const dialog = modal("人设库")
  const created = { ...person, descriptionPosition: 0 }
  const saved = { ...created, name: "Lena", descriptionPosition: 9 }
  const updated = { personas: [saved], defaultPersonaId: "" }
  service.TavernPersonas.mockResolvedValueOnce(empty)
    .mockResolvedValueOnce({ personas: [created], defaultPersonaId: "" })
    .mockResolvedValueOnce(updated)
    .mockResolvedValueOnce({ personas: [saved], defaultPersonaId: "A" })
    .mockResolvedValueOnce(updated)
  service.TavernSavePersona.mockResolvedValueOnce(created).mockResolvedValueOnce(saved)
  await editPersonaLibrary(dialog, changed)
  input(dialog, "input[type=text]", created.name)
  input(dialog, "textarea", created.description)
  click(dialog, "保存到人设库")
  await ready(dialog)
  expect(service.TavernSavePersona).toHaveBeenCalledExactlyOnceWith({ ...created, id: "" })
  expect(dialog.querySelector("select")?.value).toBe("A")
  input(dialog, "input[type=text]", "Lena")
  dialog.querySelector<HTMLInputElement>("input[type=checkbox]")!.click()
  click(dialog, "保存修改")
  await ready(dialog)
  expect(service.TavernSavePersona).toHaveBeenLastCalledWith(saved)
  click(dialog, "设为默认")
  await ready(dialog)
  expect(service.TavernSetDefaultPersona).toHaveBeenCalledExactlyOnceWith("A")
  expect(dialog.querySelector("select")?.textContent).toContain("Lena · 默认")
  click(dialog, "取消默认")
  await ready(dialog)
  expect(service.TavernSetDefaultPersona).toHaveBeenLastCalledWith("")
  expect(changed).toHaveBeenCalledTimes(4)
  expect(changed).toHaveBeenLastCalledWith(updated)
})

test("deletion requires a live confirmation and keeps the open chat snapshot", async () => {
  const dialog = modal("预设与人设")
  const apply = vi.fn()
  const choice = { presetId: "P", persona: person }
  service.TavernPrompts.mockResolvedValue({
    ...library,
    choice,
    presets: [{ id: "P", name: "Book", preview: "" }],
  })
  service.TavernPersonas.mockResolvedValueOnce(library).mockResolvedValueOnce(empty)
  await editPrompts(dialog, "card", "chat", apply, changed)
  click(dialog, "人设库")
  const editor = document.querySelector<HTMLDialogElement>("dialog[aria-label=人设库]")!
  await ready(editor)
  click(editor, "删除")
  const confirmation = () => document.querySelector<HTMLDialogElement>("dialog[aria-label=确认删除]")!
  const cancelled = confirmation()
  expect(cancelled.textContent).toContain("Mina")
  click(cancelled, "取消")
  click(cancelled, "确定")
  await Promise.resolve()
  expect(service.TavernDeletePersona).not.toHaveBeenCalled()
  click(editor, "删除")
  click(confirmation(), "确定")
  await ready(editor)
  expect(service.TavernDeletePersona).toHaveBeenCalledExactlyOnceWith("A")
  expect(changed).toHaveBeenCalledExactlyOnceWith(empty)
  editor.close()
  expect(dialog.querySelector<HTMLInputElement>("input[type=text]")!.value).toBe("Mina")
  expect(dialog.querySelector<HTMLSelectElement>("select[aria-label=选择人设]")!.value).toBe("")
  expect(service.TavernSetPrompts).not.toHaveBeenCalled()
  click(dialog, "保存")
  await vi.waitFor(() => expect(apply).toHaveBeenCalledOnce())
  expect(service.TavernSetPrompts).toHaveBeenCalledExactlyOnceWith("card", "chat", {
    presetId: "P",
    persona: { ...person, id: "" },
  })
})

test("failed edits retain the draft and a failed reload cannot repeat a successful write", async () => {
  const dialog = modal("人设库")
  service.TavernPersonas.mockResolvedValueOnce(library).mockRejectedValueOnce(new Error("reload"))
  service.TavernSavePersona.mockRejectedValueOnce(new Error("tavern/invalid-persona")).mockResolvedValueOnce(
    person,
  )
  await editPersonaLibrary(dialog, changed)
  input(dialog, "textarea", "draft")
  click(dialog, "保存修改")
  await ready(dialog)
  expect(dialog.querySelector("textarea")!.value).toBe("draft")
  expect(dialog.textContent).toContain("找不到人设")
  click(dialog, "保存修改")
  await vi.waitFor(() => expect(dialog.textContent).toContain("已保存更改"))
  expect(dialog.querySelector("fieldset")!.disabled).toBe(true)
  click(dialog, "保存修改")
  expect(service.TavernSavePersona).toHaveBeenCalledTimes(2)
  expect(changed).not.toHaveBeenCalled()
})

test("sensitive fields are masked on read and cannot be saved as a profile or chat snapshot", async () => {
  const secret = crypto.randomUUID()
  const masked = { ...person, description: "token=" + secret }
  service.TavernPersonas.mockResolvedValue({ personas: [masked], defaultPersonaId: "A" })
  const editor = modal("人设库")
  await editPersonaLibrary(editor, changed)
  expect(editor.querySelector("textarea")!.value).not.toContain(secret)
  click(editor, "保存修改")
  input(editor, "textarea", "password=" + secret)
  click(editor, "保存修改")
  expect(service.TavernSavePersona).not.toHaveBeenCalled()
  editor.close()
  const dialog = modal("预设与人设")
  service.TavernPrompts.mockResolvedValue({ ...library, choice: { presetId: "", persona: person } })
  await editPrompts(dialog, "card", "chat", vi.fn())
  input(dialog, "input[type=text]", "token=" + secret)
  click(dialog, "保存")
  expect(service.TavernSetPrompts).not.toHaveBeenCalled()
})

test("editing a reusable persona preserves the active chat until the updated profile is selected and saved", async () => {
  const dialog = modal("预设与人设")
  const updated = { ...person, name: "Rin" }
  service.TavernPrompts.mockResolvedValue({ ...library, choice: { presetId: "", persona: person } })
  service.TavernPersonas.mockResolvedValueOnce(library).mockResolvedValueOnce({ ...library, personas: [updated] })
  service.TavernSavePersona.mockResolvedValueOnce(updated)
  await editPrompts(dialog, "card", "chat", vi.fn(), changed)
  click(dialog, "人设库")
  const editor = document.querySelector<HTMLDialogElement>("dialog[aria-label=人设库]")!
  await ready(editor)
  input(editor, "input[type=text]", updated.name)
  click(editor, "保存修改")
  await ready(editor)
  editor.close()
  expect(service.TavernSavePersona).toHaveBeenCalledExactlyOnceWith(updated)
  expect(service.TavernSetPrompts).not.toHaveBeenCalled()
  expect(dialog.querySelector<HTMLInputElement>("input[type=text]")!.value).toBe(person.name)
  const select = dialog.querySelector<HTMLSelectElement>("select[aria-label=选择人设]")!
  expect(select.value).toBe("")
  select.value = person.id
  select.dispatchEvent(new Event("change"))
  expect(dialog.querySelector<HTMLInputElement>("input[type=text]")!.value).toBe(updated.name)
  click(dialog, "保存")
  expect(service.TavernSetPrompts).toHaveBeenCalledExactlyOnceWith("card", "chat", {
    presetId: "",
    persona: updated,
  })
})
