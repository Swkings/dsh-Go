import * as service from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type { DirectorState } from "../../bindings/github.com/Swkings/dsh-Go/internal/tavern/models"
import { tr } from "../i18n"
import { button, el } from "../ui"
import { row } from "./common"
import { legacyEventPrompts } from "./tavernLegacyEvents"

type Write = () => Promise<DirectorState>

export function directorPermissions(cardID: string, id: string, save: (enabled: boolean, write: Write) => void) {
  const review = el("fieldset", "tavern-library tool-list")

  function dismiss() {
    review.remove()
    review.replaceChildren()
  }

  function permission(name: string, confirm: string, warning: string) {
    const root = el("section", "tavern-" + name + " tool-list")
    root.hidden = true
    const toggle = el("input", "tavern-" + name + "-toggle")
    toggle.type = "checkbox"
    const title = el("span")
    const label = el("label", "tool-row")
    label.append(toggle, title)
    const note = el("p", "muted")

    function show(
      available: boolean,
      enabled: boolean,
      caption: string,
      hint: string,
      write: (on: boolean) => Promise<DirectorState>,
    ) {
      root.hidden = !available && !enabled
      if (root.hidden) {
        root.replaceChildren()
        return
      }
      // Keep the focused control in place during director polling.
      if (!root.contains(toggle)) root.append(label, note)
      title.textContent = caption
      note.textContent = hint
      toggle.checked = enabled
      toggle.onchange = () => {
        toggle.checked = enabled
        if (toggle.disabled || !root.contains(toggle)) return
        if (enabled) return save(false, () => write(false))
        const back = button(tr("取消"))
        const agree = button(confirm, undefined, "primary tavern-" + name + "-confirm")
        back.onclick = () => {
          if (!root.contains(back)) return
          dismiss()
          controls(false, false)
          toggle.focus()
        }
        // Bind consent to the exact grant shown, never a later registry read.
        agree.onclick = () => {
          if (root.contains(agree)) save(true, () => write(true))
        }
        review.append(el("p", "", warning), row(back, agree))
        root.append(review)
        controls(false, false)
        back.focus()
      }
    }
    return { root, toggle, show }
  }

  const memory = permission(
    "memory",
    tr("确认开启导演记忆"),
    tr(
      "授权适用于本对话的所有分支，数量按当前分支计算。即使没有导演计划，主回复模型也可能收到当前路径命中的分支记忆。",
    ) +
      " " +
      tr(
        "辅助模型可收到记忆标题和标识，主回复模型可收到命中、常驻或预取的记忆正文。世界书宏可修改变量。生成的回复和变量仍可能随对话导出。",
      ),
  )
  const scope = el("p", "muted tavern-pack-grant-scope")
  scope.hidden = true
  const stateEvents = permission(
    "pack-state-events",
    tr("确认允许事件修改状态"),
    tr(
      "回复正常完成后，酒馆先处理工具调用和普通规则，再由玩法包事件按当前状态定义的权限修改状态。状态变化可能推进章节或解锁结局。主模型可能收到更新后的公开状态摘要。状态和提示原文可能随对话导出到 JSONL，分享前请检查。",
    ),
  )
  const prompts = permission(
    "pack-prompts",
    tr("确认开启玩法包事件提示"),
    tr(
      "开启自动导演后，命中的事件提示会在完整回复后排队，原文可随之后的请求发送给主模型，影响回复。即使尚未发送，提示原文也会随对话导出到 JSONL，分享前请检查。",
    ),
  )

  const legacy = legacyEventPrompts(cardID, id, write => save(true, write))

  function controls(saving: boolean, running: boolean) {
    legacy.root.disabled = saving || running || !!review.parentElement
    review.disabled = saving || running
    for (const { toggle } of [memory, stateEvents, prompts])
      toggle.disabled = saving || (!toggle.checked && (running || !!review.parentElement))
  }

  function display(next: DirectorState) {
    dismiss()
    legacy.display(next)
    memory.show(
      !!next.memoryCount,
      next.memoryEnabled,
      tr("导演记忆 · {0} 条", next.memoryCount),
      tr("仅用于当前对话，与自动导演分开设置。切换后，旧计划和笔记失效。关闭会停止正在运行的导演任务。"),
      on => service.TavernSetDirectorMemory(cardID, id, on),
    )
    const stateRegistry = next.packStateEventsRegistry
    const stateAvailable = next.packStateEventsAvailable && !!stateRegistry
    const stateHint = stateAvailable
      ? tr("本对话中的玩法包事件需要此授权。关闭自动导演或状态自动更新会暂停执行。含提示的规则还需单独授权。")
      : tr("当前分支暂时无法使用此状态授权，仍可关闭授权。")
    stateEvents.show(
      stateAvailable,
      next.packStateEventsEnabled,
      tr("允许玩法包事件修改角色状态"),
      stateHint +
        " " +
        tr("更换版本或调整绑定后需重新确认。切换此授权会使旧计划失效并撤销事件提示授权，重新授权不会补发旧提示。"),
      on => service.TavernSetDirectorPackStateEvents(cardID, id, on, on ? stateRegistry : ""),
    )
    const registry = next.packPromptsRegistry
    const available = next.packPromptsAvailable && !!registry
    const hint = available
      ? tr("仅授权当前对话所选的适用玩法包。关闭自动导演会暂停执行和投递。更换版本或调整绑定后需重新确认。")
      : tr("当前分支暂时不能投递提示，仍可关闭授权。")
    prompts.show(
      available,
      next.packPromptsEnabled,
      tr("玩法包事件提示"),
      hint + " " + tr("切换授权后旧计划失效。关闭授权会停用含提示的整条规则，重新开启不会补发旧提示。"),
      on => service.TavernSetDirectorPackPrompts(cardID, id, on, on ? registry : ""),
    )
    scope.hidden =
      next.events?.card !== true || next.events.pack !== true || (stateEvents.root.hidden && prompts.root.hidden)
    scope.textContent = scope.hidden
      ? ""
      : tr("以下授权仅适用于玩法包事件。撤销后，角色卡事件仍按原规则处理，已排队的角色卡提示仍可能发送给主模型。")
  }

  return {
    sections: [memory.root, scope, stateEvents.root, prompts.root, legacy.root],
    controls,
    display,
    close: () => legacy.root.replaceChildren(),
  }
}
