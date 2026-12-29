import { BuildPresetFiles } from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type { PresetDraft, PresetFiles } from "../../bindings/github.com/Swkings/dsh-Go/internal/dsh/models"
import { api } from "../api"
import { tr } from "../i18n"
import { maskSecrets } from "../privacy"
import { requestID } from "../requestID"
import { button, el } from "../ui"
import { row } from "./common"
import type { CreatorContext } from "./presetAuthor"

function promptText(draft: PresetDraft, files: PresetFiles) {
  const dir = "dsh-preset-" + draft.id
  const request = files.replacing
    ? tr(
        "更新 Agent 预设「{0}」（{1}）：在工作区写下这两个文件（内容原样），用 plugin_manager 先移除组合包 `{3}`，再用 install_bundle 安装 `{2}` 目录。只做这些。\n\n",
        draft.name,
        draft.id,
        dir,
        files.replacing,
      )
    : tr(
        "新建 Agent 预设「{0}」（{1}）：在工作区写下这两个文件（内容原样），再用 plugin_manager 的 install_bundle 安装 `{2}` 目录。只做这些。\n\n",
        draft.name,
        draft.id,
        dir,
      )
  return [
    request + "`" + dir + "/package.json`",
    "```json",
    files.packageJSON,
    "```",
    "",
    "`" + dir + "/cordis.patch.yml`",
    "```yaml",
    files.patch + "```",
  ].join("\n")
}

interface Review {
  panel: HTMLElement
  draft: PresetDraft
  files: PresetFiles
  workspace: { id: string; label: string }
  ctx: CreatorContext
  key: string
  run: (task: () => Promise<void>) => Promise<void>
  back: () => void
  started: () => void
}

export function showPresetReview({
  panel,
  draft,
  files,
  workspace,
  ctx,
  key,
  run,
  back: restore,
  started,
}: Review) {
  const text = promptText(draft, files)
  if (text !== maskSecrets(text)) throw new Error("preset/private")
  const back = button(tr("返回编辑"))
  const send = button(tr("发送到创造模式"), undefined, "primary preset-send")

  panel.replaceChildren(
    el("p", "", tr("工作区") + " · " + (workspace.label || tr("主机默认工作区"))),
    el(
      "p",
      "",
      tr(
        "新对话会将以下内容发送给创造模式，请求在工作区写入文件并安装组合包。请检查私密信息和插件权限，安装结果以对话为准。",
      ),
    ),
  )
  if (files.replacing)
    panel.append(
      el("p", "problem", tr("更新会先移除整个组合包 {0}。若安装失败，原有功能可能不可用。", files.replacing)),
    )
  const content = el("pre", "", text)
  content.tabIndex = 0
  panel.append(content, row(back, send))

  back.focus()
  back.onclick = () => {
    panel.replaceChildren()
    restore()
  }
  // Bind the exact confirmation to its page, connection and workspace.
  function current() {
    if (!panel.closest("dialog[open]") || !send.isConnected) return false
    const selected = ctx.selectedWorkspace?.()
    if (selected?.id !== workspace.id || selected.label !== workspace.label) throw new Error("preset/stale")
    return true
  }
  send.onclick = () =>
    void run(async () => {
      if (!current()) return
      send.disabled = back.disabled = true
      let attempted = false
      try {
        const verify = async (session: string) => {
          const checked = await BuildPresetFiles(key, draft, session)
          if (promptText(draft, checked) !== text) throw new Error("preset/stale")
          return current()
        }
        if (!(await verify(""))) return
        attempted = true
        started()
        const session = await api.createWithPreset(key, "", workspace.id, "cordis")
        if (!current() || !(await verify(session))) return
        await api.sendWithFiles(key, session, text, requestID(), [], [])
        if ((await api.promptConnection()) !== key) throw new Error("dsh/disconnected")
        if (!current()) return
        panel.closest("dialog")!.close()
        ctx.openSession(session)
      } catch (e) {
        if (!attempted) {
          back.disabled = false
          throw e
        }
        throw new Error("preset/attempted")
      }
    })
}
