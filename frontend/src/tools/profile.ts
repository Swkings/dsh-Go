import { FileSliders } from "lucide"
import * as service from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import { tr, translatedLabels } from "../i18n"
import type { Tool } from "../shell"
import { button, el } from "../ui"
import { profileExport } from "./profileExport"
import { card, row } from "./common"

const status = translatedLabels({
  applied: "写入后已核对",
  conflict: "预览后数据发生了变化，请重新选择并核对。",
  rejected: "主机拒绝了更改",
  unverified: "已写入，未能核对。请检查主机设置。",
  skipped: "未提交",
  unknown: "主机未确认操作结果。请刷新核对，不要重复提交。",
})
const issues = translatedLabels({
  "share/invalid": "无法读取配置，请检查文件或配置码。",
  "share/newer": "请使用兼容的配置版本。",
  "share/too-large": "配置超过大小限制。",
  "share/kind": "请选择配置文件。对话请在「对话回放」中打开。",
  "profile/unavailable": "无法读取主机设置。",
  "profile/read-only": "只读",
  "profile/stale": "预览后数据发生了变化，请重新选择并核对。",
  "profile/selection": "预览后数据发生了变化，请重新选择并核对。",
  "dsh/disconnected": "主机已断开，请重新连接。",
})

export const profile: Tool = {
  id: "profile",
  icon: FileSliders,
  requiresConnection: true,
  get label() {
    return tr("主机设置导入与导出")
  },
  get group() {
    return tr("配置")
  },
  mount(root, ctx) {
    return mountProfile(root, ctx.host)
  },
}

// System opens have an opaque, already decoded source. They reuse this
// review, with no file/code picker or export actions inside the modal.
export function mountProfile(root: HTMLElement, host?: string, ticket?: string) {
  const input = card(
    tr("导入主机设置"),
    tr("仅将勾选的用户设置写入当前 DSH 主机。不会导入账号、密钥、脚本或插件。"),
  )
  const file = el("input")
  file.type = "file"
  file.accept = ".dshgo"
  file.setAttribute("aria-label", tr("导入主机设置"))
  const code = el("textarea")
  code.autocomplete = "off"
  code.spellcheck = false
  code.placeholder = tr("粘贴配置码，或选择 .dshgo 文件")
  code.setAttribute("aria-label", code.placeholder)
  const preview = button(tr("预览设置"))
  preview.disabled = !ticket
  const results = el("div", "tool-list profile-results")
  results.setAttribute("aria-live", "polite")
  input.append(el("strong", "", host))
  if (ticket) input.append(row(preview))
  else input.append(code, row(file, preview))
  let closed = false
  root.append(input, results)
  if (!ticket) root.append(profileExport(host, () => closed))
  function busy(active: boolean) {
    code.disabled = file.disabled = active
    preview.disabled = active || (!ticket && !code.value.trim() && !file.files?.length)
    results.replaceChildren(...(active ? [el("p", "muted", tr("正在处理…"))] : []))
  }
  function failure(error: unknown, fallback: string) {
    if (closed) return
    const reason = error instanceof Error ? error.message : String(error)
    busy(false)
    results.append(el("p", "problem", issues[reason] ?? fallback))
  }
  file.onchange = () => {
    code.value = ""
    busy(false)
  }
  code.oninput = () => {
    file.value = ""
    busy(false)
  }
  async function readPreview() {
    if (ticket) return service.PreviewOpenedProfile(ticket)
    const selected = file.files?.[0]
    if (selected && selected.size > 4 * 1024 * 1024) throw new Error("share/too-large")
    const text = selected
      ? new TextDecoder("utf-8", { fatal: true }).decode(await selected.arrayBuffer())
      : code.value
    if (closed) return
    return service.PreviewProfile(text)
  }
  preview.onclick = async () => {
    if (closed) return
    busy(true)
    try {
      const plan = await readPreview()
      if (closed) return
      if (!plan) throw new Error("profile/unavailable")
      busy(false)
      if (plan.skipped) results.append(el("p", "muted", tr("已跳过 {0} 个不支持的项目。", plan.skipped)))
      if (!plan.changes?.length) {
        results.append(el("p", "", tr("没有可导入的差异。")))
        return
      }
      const review = card(tr("主机当前值 → 导入值"))
      const choices = new Set<string>()
      const apply = button(tr("确认导入"), undefined, "primary")
      apply.disabled = true
      for (const item of plan.changes) {
        const label = el("label", "tool-row")
        const check = el("input")
        check.type = "checkbox"
        check.onchange = () => {
          if (check.checked) choices.add(item.id)
          else choices.delete(item.id)
          apply.disabled = !choices.size
        }
        const path = [item.namespace, ...(item.path ?? [])].join(".")
        const values = String(item.current ?? "—") + " → " + String(item.value)
        label.append(check, el("span", "", path + " · " + values))
        review.append(label)
      }
      apply.onclick = async () => {
        if (closed || apply.disabled) return
        apply.disabled = true
        busy(true)
        try {
          const outcome = await service.ApplyProfile(plan.id, [...choices])
          if (closed) return
          busy(false)
          for (const item of outcome ?? []) {
            const section = card(item.namespace + " · " + item.count)
            section.append(
              el("p", item.status === "applied" ? "" : "problem", status[item.status] ?? status.unknown),
            )
            results.append(section)
          }
        } catch (error) {
          failure(error, status.unknown)
        }
      }
      review.append(apply)
      results.append(review)
    } catch (error) {
      failure(error, issues["share/invalid"])
    }
  }
  return () => {
    closed = true
  }
}
