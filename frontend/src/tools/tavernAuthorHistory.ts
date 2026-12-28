import type { PackAuthorDraft } from "../../bindings/github.com/Swkings/dsh-Go/internal/tavern/models"
import { tr } from "../i18n"
import { el } from "../ui"
import { tavernError } from "./tavernError"

// Only ordinals, operations and dependencies from the reviewed revision belong in this control.
export function authorHistory(draft: PackAuthorDraft, refresh: () => void, changed: () => void) {
  const options = draft.changeOptions
  const panel = el("section", "tool-list")
  const mode = el("select", "tavern-pack-draft-mode")
  const list = el("div", "tavern-pack-resource")
  const checked = new Set<number>()
  const invalid = () => tavernError("tavern/pack-draft-selection")
  const valid =
    Array.isArray(options) &&
    options.length > 0 &&
    options.length === draft.changes &&
    options.every(
      (item, i) =>
        (item?.operation === "set" || item?.operation === "remove") &&
        (item.kind === "definition" ||
          item.kind === "other" ||
          (item.kind === "book" &&
            Number.isInteger(item.book) &&
            item.book! > 0 &&
            item.book! <= (draft.books?.length ?? 0))) &&
        (item.dependsOn == null ||
          (Array.isArray(item.dependsOn) && item.dependsOn.every(n => Number.isInteger(n) && n > 0 && n <= i))),
    )
  if (valid) {
    const label = el("label", "tool-list", tr("导出范围"))
    mode.append(
      new Option(tr("整稿（全部变更）"), "full"),
      new Option(tr("原始基线（不含变更）"), "base"),
      new Option(tr("按变更选择"), "custom"),
    )
    label.append(mode)
    list.hidden = true
    panel.append(label, list)
    mode.onchange = () => {
      list.hidden = mode.value !== "custom"
      refresh()
    }
    for (const [i, item] of options.entries()) {
      const number = i + 1
      const target =
        item.kind === "definition"
          ? tr("玩法声明")
          : item.kind === "book"
            ? tr("世界书 {0}", item.book)
            : tr("其他资源（仅供依赖）")
      const operation = item.operation === "set" ? tr("写入") : tr("删除")
      const text = tr("变更 {0} · {1} · {2}", number, target, operation)
      const requires = [...new Set(item.dependsOn)].join(", ")
      const choice = el("label", "tool-row")
      const input = el("input", "tavern-pack-draft-change")
      input.type = "checkbox"
      input.onchange = () => {
        if (input.checked) checked.add(number)
        else checked.delete(number)
        changed()
      }
      choice.append(input, el("span", "", requires ? text + " · " + tr("需要变更 {0}", requires) : text))
      list.append(choice)
    }
  }

  function problem() {
    if (!valid) return invalid()
    if (mode.value === "full" || mode.value === "base") return ""
    if (mode.value !== "custom") return invalid()
    if (!checked.size) return tr("请至少选择一项变更，或切换到原始基线。")
    for (const number of checked) {
      if (options![number - 1].dependsOn?.some(n => !checked.has(n)))
        return tavernError("tavern/pack-draft-dependency")
    }
    return ""
  }

  return {
    panel,
    problem,
    get explicit() {
      return mode.value !== "full"
    },
    numbers: () => (mode.value === "base" ? [] : [...checked].sort((a, b) => a - b)),
  }
}
