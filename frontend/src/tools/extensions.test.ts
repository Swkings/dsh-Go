// @vitest-environment jsdom
import { expect, it, vi } from "vitest"
import type { ToolContext } from "../shell"
import { plugins } from "./extensions"

const rpc = vi.hoisted(() => vi.fn())
vi.mock("../api", () => ({ rpc }))

it("lets the host enable optional bundled plugins and disable active ones without an installed flag", async () => {
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.dispatchEvent(new Event("close"))
  }
  const entries = [
    { name: "voice", installed: false, optional: true, enabled: false },
    { name: "missing", installed: false, optional: false, enabled: false },
    { name: "active", installed: false, enabled: true },
    { name: "locked", installed: false, optional: true, enabled: false, readOnlyReason: "managed" },
  ]
  rpc
    .mockResolvedValueOnce(entries)
    .mockResolvedValueOnce({ application: "applied" })
    .mockResolvedValueOnce([{ ...entries[0], enabled: true }])
  const root = document.createElement("div")
  plugins.mount(root, {} as ToolContext)
  await vi.waitFor(() => expect(root.querySelectorAll(".tool-card")).toHaveLength(4))
  const buttons = Array.from(root.querySelectorAll(".tool-card"), card => card.querySelector("button"))
  expect(buttons.map(b => b?.textContent)).toEqual(["启用", undefined, "停用", undefined])
  buttons[0]!.click()
  document.querySelector<HTMLButtonElement>("dialog button.danger")!.click()
  await vi.waitFor(() => expect(root.querySelector(".tool-card button")?.textContent).toBe("停用"))
  expect(rpc).toHaveBeenNthCalledWith(2, "pluginManager/setBundleEnabled", { name: "voice", enabled: true })
  expect(rpc).toHaveBeenLastCalledWith("pluginManager/listBundles")
})
