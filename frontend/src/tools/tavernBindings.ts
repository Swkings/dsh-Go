import * as service from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type {
  PackEdit,
  PackRef,
  PackScopeView,
  PackTarget,
  PackVersion,
} from "../../bindings/github.com/Swkings/dsh-Go/internal/tavern/models"
import { tr } from "../i18n"
import { packStoryNotice } from "./tavernStory"
import { requestID } from "../requestID"
import { button, el } from "../ui"
import { row } from "./common"
import { bindingEdits, bindingRow, type BindingRow } from "./tavernBindingsDraft"
import { bindingLinks } from "./tavernBindingsLinks"
import { bindingEditor, bindingPreview } from "./tavernBindingsRows"
import { bindingComposition } from "./tavernBindingComposition"
import { tavernError } from "./tavernError"
import type { CastShelf } from "./tavernPackCast"
import "./tavernBindings.css"

export function bindingNotices() {
  return [
    el("p", "", tr("世界书内容可能发送给模型，正则可能改写消息显示或模型输入。包内脚本和自定义工具不会执行。")),
    el(
      "p",
      "",
      tr(
        "已启用玩法包的状态定义沿用「{0}」的自动更新设置。开启后，模型可能收到公开状态摘要和当前生效来源的提示。规则可修改对话状态并发出通知。",
        tr("角色卡状态"),
      ),
    ),
    el(
      "p",
      "muted",
      tr(
        "使用公开状态的玩法包事件需在导演面板单独授权，可能影响剧情。此组合不支持秘密槽、隐藏状态或跨来源事件引用。已有对话不会自动补填缺失值。存档无效或版本不兼容时，无法编辑状态。",
      ),
    ),
    packStoryNotice(),
  ]
}

export function showBindings(
  dialog: HTMLDialogElement,
  target: PackTarget,
  refreshChat: () => void | Promise<void>,
  updateShelf: CastShelf,
  library?: { adding?: PackRef; back: () => void },
) {
  const panel = el("section", "tavern-binding-panel")
  const body = el("fieldset", "tavern-library")
  const status = el("p", "muted")
  status.setAttribute("role", "status")
  const problem = el("p", "problem")
  problem.setAttribute("role", "alert")
  const close = dialog.querySelector<HTMLButtonElement>("header button")!
  const originalClose = close.onclick
  if (library) {
    const back = button(tr("返回"))
    back.onclick = () => exit(true)
    panel.append(row(back, el("strong", "", tr("全局玩法包"))))
  }
  panel.append(...bindingNotices(), status, problem, body)
  dialog.classList.add("tavern-bindings")
  dialog.append(panel)
  dialog.scrollTop = 0
  if (!dialog.open) dialog.showModal()
  let scope: PackScopeView
  let packs: PackVersion[] = []
  let rows: BindingRow[] = []
  let edits: PackEdit[] = []
  let operation = ""
  const active = () => dialog.open && panel.parentElement === dialog

  function exit(back: boolean) {
    if (body.disabled && (edits.length || body.querySelector(".tavern-binding-links-panel"))) return
    function leave() {
      if (!back || !library) return dialog.close()
      panel.remove()
      dialog.classList.remove("tavern-bindings")
      dialog.oncancel = null
      close.onclick = originalClose
      library.back()
    }
    if (!edits.length) return leave()
    const cancel = button(tr("继续编辑"))
    cancel.onclick = () => draw()
    const discard = button(tr("放弃更改"), undefined, "danger")
    discard.onclick = leave
    body.replaceChildren(el("p", "", tr("离开后将丢弃未保存的绑定更改。")), row(cancel, discard))
    cancel.focus()
  }
  close.onclick = () => exit(false)
  dialog.oncancel = event => {
    event.preventDefault()
    exit(false)
  }

  function clear() {
    status.textContent = problem.textContent = ""
  }

  async function run(job: () => Promise<void>) {
    if (!active() || body.disabled) return
    body.disabled = true
    problem.textContent = ""
    status.textContent = tr("正在加载…")
    try {
      await job()
    } catch (error) {
      if (!active()) return
      status.textContent = ""
      problem.textContent = tavernError(error, "codes-only")
      dialog.scrollTop = 0
    } finally {
      body.disabled = false
    }
  }

  async function load(adding?: PackRef) {
    operation = ""
    edits = []
    try {
      scope = await service.TavernBindings(target)
      if (!active()) return
      packs = scope.token.domainId ? ((await service.TavernPacks(false)) ?? []) : []
    } catch (error) {
      if (!active()) return
      const retry = button(tr("刷新"))
      retry.onclick = () => run(() => load(adding))
      body.replaceChildren(row(retry))
      throw error
    }
    if (!active()) return
    rows = (scope.bindings ?? []).map(bound => bindingRow(bound.packRef, bound))
    const offered =
      adding &&
      packs.some(p => p.ref.installedPackId === adding.installedPackId && p.ref.packVersion === adding.packVersion)
    if (adding && offered) rows.push(bindingRow(adding))
    draw()
    if (adding && !offered) problem.textContent = tavernError("tavern/pack-unavailable")
  }

  function links(binding: BindingRow, pack?: PackVersion) {
    clear()
    const back = button(tr("返回编辑"))
    back.onclick = () => draw()
    body.replaceChildren(
      row(back),
      bindingLinks(binding, pack, scope.targets ?? [], {
        dialog,
        updateShelf,
        changed() {
          operation = ""
          edits = bindingEdits(scope.bindings ?? [], rows)
          clear()
        },
        run: task =>
          run(async () => {
            const message = await task()
            if (active()) status.textContent = message ?? ""
          }),
      }),
    )
    dialog.scrollTop = 0
  }

  function draw(preview?: PackScopeView) {
    clear()
    edits = bindingEdits(scope.bindings ?? [], rows)
    const save = button(operation ? tr("重试保存") : tr("保存"), undefined, "primary tavern-bindings-save")
    save.disabled = !edits.length
    save.onclick = () => run(() => submit(false))
    if (preview) {
      const edit = button(tr("返回编辑"))
      edit.onclick = () => draw()
      body.replaceChildren(
        row(edit, save),
        el("h3", "", edits.length ? tr("当前范围预览 · 尚未保存") : tr("当前范围预览 · 已保存")),
        ...bindingPreview(preview.bindings ?? []),
        ...bindingComposition(preview.composition),
      )
      dialog.scrollTop = 0
    } else {
      const editor = bindingEditor(
        rows,
        packs,
        () => {
          operation = ""
          draw()
        },
        links,
      )
      body.replaceChildren(editor)
      if (scope.token.domainId) {
        const check = button(edits.length ? tr("预览更改") : tr("预览"), undefined, "tavern-bindings-preview")
        check.onclick = () => run(() => submit(true))
        body.prepend(row(check, save))
      }
    }
    if (rows.some(r => r.reset)) status.textContent = tr("保存后将重置所选绑定的一次性记录和世界书计时。")
  }

  async function submit(preview: boolean) {
    try {
      if (preview) {
        const result = await service.TavernPreviewBindings(target, scope.token, edits)
        if (active()) draw(result)
        return
      }
      operation ||= requestID()
      await service.TavernSetBindings(target, scope.token, operation, edits)
    } catch (error) {
      if (!active()) return
      const code = error instanceof Error ? error.message : String(error)
      if (
        ["tavern/pack-revision-conflict", "tavern/pack-binding-missing", "tavern/pack-unavailable"].includes(code)
      ) {
        await load()
      } else if (!preview) {
        if (code.startsWith("tavern/pack-") && code !== "tavern/pack-storage") operation = ""
        draw()
        if (operation) {
          problem.textContent = tr("尚未确认保存结果。重试保存会沿用同一次操作。")
          dialog.scrollTop = 0
          return
        }
      }
      throw error
    }
    if (!active()) return
    // The write was acknowledged. A failed readback may only offer a read, never replay the batch.
    await refreshChat()
    if (!active()) return
    await load()
    if (active()) status.textContent = tr("绑定已保存。")
  }

  void run(() => load(library?.adding))
}
