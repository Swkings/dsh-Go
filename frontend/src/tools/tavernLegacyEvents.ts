import * as service from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type { DirectorState } from "../../bindings/github.com/Swkings/dsh-Go/internal/tavern/models"
import { tr } from "../i18n"
import { button, el } from "../ui"
import { row } from "./common"
import { tavernError } from "./tavernError"

export function legacyEventPrompts(
  cardID: string,
  id: string,
  adopt: (write: () => Promise<DirectorState>) => void,
) {
  const root = el("fieldset", "tavern-library tavern-legacy-events")
  root.hidden = true
  function display(state: DirectorState) {
    root.replaceChildren()
    root.hidden = !state.legacyEventPrompts
    if (root.hidden) return
    root.append(el("strong", "", tr("旧版待发提示 · {0} 条", state.legacyEventPrompts)))
    if (!state.enabled || !state.packStateEventsEnabled || !state.packPromptsEnabled) {
      root.append(el("p", "muted", tr("预览前请开启自动导演、玩法包事件修改状态和玩法包事件提示。")))
      return
    }
    const preview = button(tr("查看旧版待发提示"))
    const body = el("div", "tool-list")
    root.append(preview, body)
    preview.onclick = async () => {
      if (root.disabled || preview.disabled || !root.contains(preview)) return
      preview.disabled = true
      body.replaceChildren(el("p", "muted", tr("正在加载…")))
      try {
        const queue = await service.TavernLegacyEventPrompts(cardID, id)
        if (!root.contains(preview)) return
        if (!queue.prompts?.length) throw new Error("tavern/director-pack-prompts-unavailable")
        const list = el("ol", "tavern-legacy-prompts")
        for (const prompt of queue.prompts) list.append(el("li", "", prompt))
        const cancel = button(tr("取消"))
        const confirm = button(tr("将以上提示加入本分支待发队列"), undefined, "primary")
        cancel.onclick = () => {
          body.replaceChildren()
          preview.disabled = false
          preview.focus()
        }
        confirm.onclick = () => {
          if (!root.disabled && root.contains(confirm))
            adopt(() => service.TavernAdoptLegacyEventPrompts(cardID, id, queue.revision))
        }
        body.replaceChildren(
          list,
          el(
            "p",
            "muted",
            tr("确认不会立即发送。之后的请求可能把以上原文发给主模型，收到完整回复后才从本分支移除。"),
          ),
          row(cancel, confirm),
        )
        cancel.focus({ preventScroll: true })
      } catch (error) {
        preview.disabled = false
        const problem = el("p", "problem", tavernError(error, "codes-only"))
        problem.setAttribute("role", "alert")
        body.replaceChildren(problem)
      }
    }
  }
  return { root, display }
}
