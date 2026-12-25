import { tr } from "./i18n"
import type { ForkOutcome } from "../bindings/github.com/Swkings/dsh-Go/internal/dsh/models"
import { button, el, modal, notify } from "./ui"

// A completed fork is never retried merely because the copied inbox or
// inherited title could not be cleaned up.
export function reportFork(outcome: ForkOutcome) {
  if (outcome.queueStateUnknown || outcome.leftQueued > 0) {
    const warning = modal(tr("已分叉，请核对新会话"))
    const detail = outcome.queueStateUnknown
      ? tr("未能读取分支的队列。")
      : tr("有 {0} 条继承的排队消息未确认移除。", outcome.leftQueued)
    const close = button(tr("知道了"))
    close.onclick = () => warning.close()
    warning.append(
      el("p", "problem", tr("{0}发送新消息时，主机可能同时执行这些消息。请先在主机中检查。", detail)),
      close,
    )
    warning.showModal()
  } else {
    notify(outcome.titleFailed ? tr("已分叉，主机未确认标题变更") : tr("已创建对话分支"))
  }
}
