import type { AgentRun, StateRunReceipt } from "../../bindings/github.com/Swkings/dsh-Go/internal/tavern/models"
import { tr, translatedLabels } from "../i18n"
import { el } from "../ui"

const actors = translatedLabels({ model: "模型", rules: "规则", user: "你" })
const operations = translatedLabels({
  set: "写入", add: "调整数值", push: "追加列表项", remove: "移除值", move: "移动值",
  derive: "计算派生值", rule: "判断规则",
})
const judgments = translatedLabels({
  matched: "条件满足", not_matched: "条件不满足", once_skipped: "已触发过，本次跳过",
  condition_error: "条件求值失败", runtime_error: "无法读取规则记录",
})

// A receipt's reason and conflict details can contain the actual state.
// Give the user a local explanation without displaying any provider text.
function problem(code: string) {
  switch (code) {
    case "terminal-interrupted": case "terminal-not-normal":
      return tr("回复未正常结束。")
    case "duplicate_id":
      return tr("工具调用标识重复。")
    case "tool_call_limit": case "tool_arguments_limit": case "operations_limit":
    case "rule_actions_limit": case "rule_effects_limit":
      return tr("超过本轮处理上限。")
    case "permission": case "hidden": case "derived": case "model_capability":
    case "tool-not-offered": case "unsupported_subtree": case "session_read_only":
      return tr("当前状态不允许此操作。")
    case "unknown_path": case "unknown_value": case "array_index": case "missing_parent":
    case "missing_source": case "pointer": case "pointer_escape": case "legacy-pointer":
      return tr("找不到有效的状态路径。")
    case "invalid_arguments_json": case "invalid_arguments_value": case "missing_arguments": case "invalid_field_type":
    case "arguments_not_object": case "incomplete-tool-arguments": case "tool-parameters": case "operation_shape":
      return tr("工具参数或操作格式无效。")
    case "value_required": case "value_missing":
      return tr("缺少必填的状态值。")
    case "value_type":
      return tr("值的类型与角色卡要求不符。")
    case "model_value": case "add_number": case "push_array": case "move_ancestor": case "remove_root":
    case "candidate_invalid":
      return tr("状态值不符合角色卡的限制。")
  }
  if (/^(value|step|numeric)_/.test(code)) return tr("状态值不符合角色卡的限制。")
  if (/^derive_/.test(code)) return tr("请检查角色卡的状态定义和规则。")
  return tr("问题详情不可用。")
}

function problems(codes?: string[] | null) {
  return [...new Set(codes?.map(problem))].join(" ")
}

function receipt(item: StateRunReceipt, committed: boolean) {
  const row = el("li")
  const parts = [actors[item.actor] ?? tr("其他")]
  if (item.skipped) {
    parts.push(tr("跳过 {0} 项", item.skipped))
  } else {
    parts.push(operations[item.op] ?? tr("其他"))
    if (item.op === "rule" && item.status && judgments[item.status]) {
      parts.push(judgments[item.status])
      if (item.actionAccepted === true) parts.push(tr("有动作被接受"))
      if (item.actionAccepted === false) parts.push(tr("没有动作被接受"))
      if (item.consumedOnce && committed) parts.push(tr("已计入一次性触发"))
    } else if (item.accepted) {
      parts.push(item.changed ? tr("已接受，有变更") : tr("已接受，无变更"))
    } else {
      parts.push(tr("已拒绝"))
    }
  }
  if (item.conflict) parts.push(tr("原值与预期不符"))
  if (item.clamps) parts.push(tr("按限制调整 {0} 处", item.clamps))
  row.append(el("span", item.accepted ? "" : "problem", parts.join(" · ")))
  const issue = problems(item.codes)
  if (issue) row.append(el("small", "muted", issue))
  return row
}

export function runAudit(run: AgentRun) {
  const audit = run.audit
  if (!run.node || !audit || !["state.tool", "state.rules", "state.user", "state.tool_batch", "state.terminal"].includes(run.kind)) return
  if (!audit.codes?.length && !audit.receipts?.length) return
  const details = el("details", "tavern-run-audit")
  details.append(el("summary", "", tr("操作收据")))
  // A full chat window can have hundreds of operations on each row.
  details.ontoggle = () => {
    if (!details.open) return
    details.ontoggle = null
    if (!run.committed) details.append(el("p", "problem", tr("本次未提交，已接受的操作也未保存。")))
    const issue = problems(audit.codes)
    if (issue) details.append(el("p", "", issue))
    if (audit.receipts?.length) {
      const list = el("ol")
      for (const op of audit.receipts) list.append(receipt(op, run.committed))
      details.append(list)
    }
  }
  return details
}
