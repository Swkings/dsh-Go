import { tr, locale } from "../i18n"
import { ArrowDownToLine, Trash2 } from "lucide"
import { maskSecrets } from "../privacy"
import { button, el, modal, notify } from "../ui"
import { row } from "./common"
import { type Detail, type Entry, explain, targetOf, titleOf, workshopCall } from "./workshopModel"
import { petPreview } from "./workshopPet"
import { themePreview } from "./workshopTheme"

interface Options {
  item: Entry
  current?: Entry
  imported?: Detail
  local: boolean
  canFiles: boolean
  lifetime: AbortSignal
  changed: (message: string) => Promise<void>
  searchTag: (tag: string) => void
}

export function showDetails({ item, current, imported, local, canFiles, lifetime, changed, searchTag }: Options) {
  const title = maskSecrets(titleOf(item))
  const dialog = modal(title)
  dialog.classList.add("ws-detail")
  const close = () => dialog.close()
  const control = new AbortController()
  let staged = imported?.importId
  let working = false
  let applying = false
  lifetime.addEventListener("abort", close, { once: true })
  dialog.addEventListener(
    "close",
    () => {
      lifetime.removeEventListener("abort", close)
      control.abort()
      if (!working) discard()
    },
    { once: true },
  )

  function discard() {
    if (!staged) return
    void workshopCall("discard", { importId: staged }).catch(e => notify(explain(e)))
    staged = undefined
  }

  const details = el("div", "ws-description")
  const data = [
    item.kind === "theme" ? tr("主题") : tr("桌宠"),
    item.builtin ? tr("应用内置") : item.author,
    item.version && `v${item.version}`,
    item.size >= 1048576
      ? `${(item.size / 1048576).toLocaleString(locale(), { maximumFractionDigits: 2 })} MiB`
      : item.size > 0
        ? `${Math.ceil(item.size / 1024)} KiB`
        : "",
  ]
  details.append(el("p", "", maskSecrets(data.filter(Boolean).join(" · "))))
  if (item.description) details.append(el("div", "", maskSecrets(item.description)))
  if (item.tags?.length) {
    const tags = row()
    for (const value of item.tags) {
      const tag = button(`#${maskSecrets(value)}`, undefined, "ws-tag")
      tag.onclick = () => {
        close()
        searchTag(value)
      }
      tags.append(tag)
    }
    details.append(tags)
  }
  const about = el("details")
  about.append(el("summary", "", tr("来源与校验信息")))
  const date = item.updatedAt || item.publishedAt
  const rows = [
    [tr("资源标识"), item.id],
    [tr("作者"), item.author],
    [tr("许可证"), item.license],
    [tr("来源"), item.source],
    [tr("更新日期"), date && new Date(date).toLocaleDateString(locale())],
    [tr("最低应用版本"), item.minApp],
    ["SHA-256", item.sha256],
  ]
  for (const [label, value] of rows) {
    if (value) about.append(el("small", "", label), el("div", "", maskSecrets(value)))
  }
  details.append(about)
  const preview = el("div", "ws-preview")
  const status = el("p", "muted")
  status.setAttribute("role", "status")
  const problem = el("p", "problem")
  problem.setAttribute("role", "alert")
  const controls = row()
  controls.classList.add("ws-controls")
  const confirmation = el("div", "ws-confirmation")
  const same = current?.sha256 === item.sha256
  const installedHash = item.installedHash || current?.sha256
  const existing = !!current || item.installed
  const target = targetOf(item)
  const active = local ? item.active : !!current?.active
  dialog.append(preview, details, status, problem, confirmation, controls)

  function lock(value: boolean) {
    working = value
    controls.inert = confirmation.inert = details.inert = preview.inert = value
    dialog.querySelector<HTMLButtonElement>("header button")!.disabled = value
    dialog.setAttribute("aria-busy", String(value))
  }
  dialog.oncancel = event => {
    if (working) event.preventDefault()
  }

  async function mutate(action: string, args: Record<string, unknown>, message: string) {
    if (working || !dialog.open) return
    lock(true)
    problem.textContent = ""
    status.textContent = action === "install" && !imported ? tr("正在下载并校验资源…") : tr("正在处理…")
    try {
      const result = await workshopCall<{ ok?: boolean; cancelled?: boolean }>(action, args)
      if (result.cancelled) {
        status.textContent = tr("已取消。")
        return
      }
      if (!result.ok) throw new Error("workshop_bad_response")
      if (action === "export") {
        status.textContent = message
        return
      }
      if (action === "install") staged = undefined
      close()
      await changed(message)
    } catch (e) {
      status.textContent = ""
      problem.textContent = explain(e)
      if (!dialog.open) notify(problem.textContent)
    } finally {
      lock(false)
      if (!dialog.open) discard()
    }
  }

  function confirm(label: string, description: string, run: () => void) {
    controls.hidden = true
    const yes = button(label, undefined, "danger")
    const no = button(tr("取消"))
    no.onclick = () => {
      confirmation.replaceChildren()
      controls.hidden = false
      controls.querySelector("button")?.focus()
    }
    yes.onclick = run
    confirmation.replaceChildren(el("p", "", description), row(no, yes))
    no.focus()
  }

  if (item.unavailable && !local) problem.textContent = explain(item.unavailable)
  if (local || same) {
    const apply = button(
      active
        ? item.kind === "theme"
          ? tr("恢复默认主题")
          : tr("收起桌宠")
        : item.kind === "theme"
          ? tr("应用主题")
          : tr("显示桌宠"),
      undefined,
      "primary",
    )
    apply.onclick = () =>
      mutate(
        "apply",
        active ? { kind: item.kind, id: "" } : target,
        active ? tr("已恢复默认设置。") : tr("已启用「{0}」。", title),
      )
    controls.append(apply)
    if (local && !item.builtin) {
      if (canFiles) {
        const save = button(tr("导出 ZIP"), ArrowDownToLine)
        save.onclick = () => mutate("export", target, tr("已导出资源包。分享前请核对内容和许可。"))
        controls.append(save)
      }
      const remove = button(tr("卸载"), Trash2, "danger")
      remove.onclick = () =>
        confirm(
          tr("确认卸载"),
          tr("要从本机移除「{0}」吗？{1}", title, active ? tr("卸载后将恢复默认设置。") : ""),
          () => {
            void mutate("uninstall", target, tr("已卸载「{0}」。", title))
          },
        )
      controls.append(remove)
    }
  } else if (!item.unavailable && !current?.builtin) {
    const install = button(
      existing ? tr("更新或替换") : imported ? tr("安装到本机") : tr("下载并安装"),
      undefined,
      "primary",
    )
    install.onclick = () => {
      const args = imported ? { importId: imported.importId } : target
      const submit = () =>
        mutate(
          "install",
          existing ? { ...args, replace: true, installedHash } : args,
          tr("「{0}」已安装。{1}", title, active ? tr("正在使用新版本。") : tr("可在已安装列表中启用。")),
        )
      if (existing) {
        const old = current ? maskSecrets(titleOf(current)) : item.id
        confirm(
          tr("确认替换"),
          tr("本机的「{0}」将被覆盖，无法撤销。{1}", old, active ? tr("正在使用的外观也会更新。") : ""),
          submit,
        )
      } else void submit()
    }
    controls.append(install)
  }

  function display(data: Detail) {
    if (control.signal.aborted) return
    if (data.entry.kind !== item.kind || data.entry.id !== item.id || data.entry.sha256 !== item.sha256)
      throw new Error("workshop_catalog_changed")
    preview.replaceChildren(item.kind === "theme" ? themePreview(data, dialog) : petPreview(data, dialog))
  }

  async function load() {
    if (applying) return
    applying = true
    preview.replaceChildren(el("p", "", local ? tr("正在读取本机资源…") : tr("正在下载并校验预览…")))
    try {
      display(imported || (await workshopCall<Detail>("detail", { ...target, local }, control.signal)))
    } catch (e) {
      if (control.signal.aborted) return
      const retry = button(tr("重新预览"))
      retry.onclick = load
      preview.replaceChildren(el("p", "problem", explain(e)))
      if (!imported) preview.append(retry)
    } finally {
      applying = false
    }
  }

  if (local || imported) void load()
  else if (!item.unavailable) {
    const view = button(tr("下载并预览"))
    view.onclick = load
    preview.append(view, el("small", "", tr("将临时下载完整资源包，不写入本机资源库。")))
  }
  dialog.showModal()
}
