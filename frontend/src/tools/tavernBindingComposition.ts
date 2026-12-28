import type { PackCompositionView } from "../../bindings/github.com/Swkings/dsh-Go/internal/tavern/models"
import { tr } from "../i18n"
import { maskSecrets } from "../privacy"
import { el } from "../ui"
import { row } from "./common"
import { bindingTag } from "./tavernBindingsRows"

export function bindingComposition(view?: PackCompositionView | null) {
  if (!view?.rows?.length) return []
  const panel = el("section", "tavern-binding-composition")
  panel.append(
    el("h3", "", tr("组合预览 · 主卡视角")),
    el("p", "muted", tr("按顺序列出各绑定可提供的内容。引用检查不会执行包内动作。")),
  )
  if (view.bookConflict)
    panel.append(el("p", "problem", tr("玩法包和已有世界书的标识冲突。请停用其中一个来源后重试。")))
  if (view.state) {
    const { rules, replacements, issues } = view.state
    panel.append(el("p", "", tr("已识别状态规则 {0} 条 · 被替换的字段 {1} 个", rules, replacements)))
    if (issues?.length) panel.append(el("p", "problem", tr("问题码 · {0}", maskSecrets(issues.join(" · ")))))
  }
  if (view.events) {
    const { handlers, issues } = view.events
    panel.append(el("p", "", tr("可用的本地通知与解锁处理器 · {0}", handlers)))
    if (issues?.length) panel.append(el("p", "problem", tr("问题码 · {0}", maskSecrets(issues.join(" · ")))))
  }
  if (!view.stateReferencesEligible)
    panel.append(el("p", "problem", tr("状态规则中的事件引用无效或有歧义。")))
  if (!view.eventReferencesEligible)
    panel.append(el("p", "problem", tr("事件规则中的事件引用无效或有歧义。")))
  for (const item of view.rows) {
    const block = el("article", "tavern-binding")
    const scope =
      item.scope === "global"
        ? tr("全局玩法包")
        : item.scope === "character"
          ? tr("角色玩法包")
          : tr("对话玩法包")
    const roles = []
    if (item.worldInfo) roles.push(tr("世界书"))
    if (item.regex) roles.push(tr("正则规则"))
    if (item.definition) roles.push(tr("玩法声明"))
    block.append(
      row(
        el("strong", "", maskSecrets(item.name)),
        el("small", "muted", scope + " · " + bindingTag(item.bindingId)),
      ),
      el("small", "muted", roles.join(" · ")),
      el("p", "", tr("已解析引用 {0}/{1} · 已确认角色 {2}", item.resolved, item.references, item.cast)),
    )
    if (item.issues?.length)
      block.append(el("p", "problem", tr("问题码 · {0}", maskSecrets(item.issues.join(" · ")))))
    panel.append(block)
  }
  return [panel]
}
