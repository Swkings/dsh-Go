import { ChevronRight } from "lucide"
import * as service from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type {
  PackMember,
  PackRef,
  PackResource,
  PackRevision,
  PackVersion,
} from "../../bindings/github.com/Swkings/dsh-Go/internal/tavern/models"
import { tr, translatedLabels } from "../i18n"
import { maskSecrets } from "../privacy"
import { requestID } from "../requestID"
import { button, el, icon } from "../ui"
import { row } from "./common"
import { tavernError } from "./tavernError"
import { packCast, type CastShelf } from "./tavernPackCast"
import { showBindings } from "./tavernBindings"
import "./tavernPacks.css"

const kinds = translatedLabels({
  lorebook: "世界书",
  castCard: "角色卡",
  regex: "正则规则",
  quickReplies: "快捷回复",
  asset: "素材文件",
  opaque: "未解析资源",
})

function versionLabel(pack: PackVersion) {
  const version = maskSecrets(pack.ref.packVersion)
  return pack.removed ? tr("{0}（已移除）", version) : version
}

function issues(codes: string[]) {
  return el("p", "problem", tr("问题码 · {0}", codes.map(maskSecrets).join(" · ")))
}

type PendingRemoval = { id: string; expected: PackRevision }
type PackAction = () => Promise<void | string>

export function packLibrary(
  dialog: HTMLDialogElement,
  updateShelf: CastShelf,
  refreshChat: () => Promise<void> | void,
) {
  let includeRemoved = false
  const body = el("fieldset", "tavern-library")
  const status = el("p", "muted")
  status.setAttribute("role", "status")
  const problem = el("p", "problem")
  problem.setAttribute("role", "alert")
  dialog.classList.add("tavern-packs")
  dialog.append(status, problem, body)
  dialog.showModal()

  function show(...items: HTMLElement[]) {
    status.textContent = problem.textContent = ""
    body.replaceChildren(...items)
    dialog.scrollTop = 0
  }

  async function run(task: PackAction) {
    if (!dialog.open || body.disabled) return
    body.disabled = true
    status.textContent = tr("正在加载…")
    problem.textContent = ""
    try {
      const message = await task()
      if (dialog.open) status.textContent = message ?? ""
    } catch (error) {
      if (!dialog.open) return
      status.textContent = ""
      problem.textContent = tavernError(error, "codes-only")
      dialog.scrollTop = 0
    } finally {
      body.disabled = false
    }
  }

  function back() {
    const b = button(tr("返回列表"))
    b.onclick = () => run(() => load())
    return b
  }

  function globalBindings(adding?: PackRef) {
    const b = button(
      adding ? tr("添加到全局") : tr("全局玩法包"),
      undefined,
      adding ? "tavern-bindings-add-global" : "tavern-bindings-global",
    )
    b.onclick = () => {
      body.remove()
      status.remove()
      problem.remove()
      status.textContent = problem.textContent = ""
      showBindings(dialog, { kind: "global" }, refreshChat, {
        adding,
        back: () => {
          dialog.append(status, problem, body)
          b.focus()
        },
      })
    }
    return b
  }

  async function load(ref?: PackRef, pending?: PendingRemoval) {
    if (!dialog.open) return
    // The list filter never hides versions in the version picker, including a just-removed one.
    try {
      const packs = (await service.TavernPacks(!!ref || includeRemoved)) ?? []
      if (!dialog.open) return
      if (!ref) return list(packs)
      const versions = packs.filter(p => p.ref.installedPackId === ref.installedPackId).reverse()
      const pack = versions.find(p => p.ref.packVersion === ref.packVersion)
      if (!pack) throw new Error("tavern/pack-missing")
      detail(pack, versions, pending)
    } catch (error) {
      if (!dialog.open) return
      // Even when the write succeeded, refreshing may fail. Never retry a write from here.
      const retry = button(tr("刷新"))
      retry.onclick = () => run(() => load(ref, pending))
      show(ref ? row(back(), retry) : row(retry))
      throw error
    }
  }

  function list(packs: PackVersion[]) {
    const pick = button(tr("导入玩法包"), undefined, "primary tavern-pack-import")
    pick.onclick = () =>
      run(async () => {
        const imported = await service.TavernImportPack()
        if (!imported || !dialog.open) return
        await load(imported.version.ref)
        return imported.reused ? tr("此版本已导入，内容相同。") : tr("玩法包已导入。")
      })
    const removed = el("input")
    removed.type = "checkbox"
    removed.checked = includeRemoved
    removed.onchange = () =>
      run(async () => {
        includeRemoved = removed.checked
        await load()
      })
    const filter = el("label", "tool-row")
    filter.append(removed, tr("显示已移除的版本"))
    show(
      row(pick, globalBindings(), filter),
      el("p", "", tr("导入 .dshpack 只会保存玩法包，不会自动启用或创建角色。")),
    )
    if (!packs.length) body.append(el("p", "", tr("暂无玩法包。")))
    const groups = new Map<string, PackVersion[]>()
    for (const pack of packs) {
      const id = pack.ref.installedPackId
      if (!groups.has(id)) groups.set(id, [])
      groups.get(id)!.push(pack)
    }
    for (const versions of groups.values()) {
      const pack = versions.at(-1)!
      const entry = button("", undefined, "tavern-pack-entry")
      const title = el("span")
      title.append(el("strong", "", maskSecrets(pack.name)))
      if (pack.name !== pack.externalPackId) title.append(el("small", "", maskSecrets(pack.externalPackId)))
      const info = el("span", "", versionLabel(pack))
      if (versions.length > 1) info.append(el("small", "", tr("{0} 个版本", versions.length)))
      entry.append(title, info, icon(ChevronRight))
      entry.onclick = () => run(() => load(pack.ref))
      body.append(entry)
    }
  }

  function detail(pack: PackVersion, versions: PackVersion[], pending?: PendingRemoval) {
    const { ref, availability } = pack
    const title = maskSecrets(pack.name)
    const picker = el("select", "tavern-pack-version")
    picker.setAttribute("aria-label", tr("版本"))
    for (const version of versions) picker.add(new Option(versionLabel(version)))
    picker.selectedIndex = versions.indexOf(pack)
    picker.disabled = versions.length === 1
    picker.onchange = () => detail(versions[picker.selectedIndex], versions)
    const save = button(tr("导出原文件"), undefined, "tavern-pack-export")
    save.onclick = () => exportFile()
    const actions = row(save)
    if (!pack.removed) {
      const remove = button(tr("移除此版本"), undefined, "danger")
      remove.onclick = () =>
        confirm(
          button(tr("确认移除"), undefined, "danger"),
          tr(
            "此版本将从默认列表隐藏，所有绑定到此版本的世界书和正则规则将停止生效。仍可查看、导出和选卡创建角色。再次导入相同文件不会恢复显示。",
          ),
          withdraw,
        )
      actions.append(globalBindings(ref), remove)
    }
    show(row(back(), el("strong", "", title)), row(el("span", "", tr("版本")), picker))
    if (pack.name !== pack.externalPackId) body.append(el("p", "", maskSecrets(pack.externalPackId)))
    body.append(el("small", "muted", tr("内容摘要 · {0}", maskSecrets(pack.digest))), actions)
    if (pack.issues?.length) body.append(issues(pack.issues))
    if (pack.cast?.length) {
      body.append(el("h3", "", tr("清单角色 · {0}", pack.cast.length)))
      for (const member of pack.cast) {
        const item = el("article", "tavern-pack-member")
        item.append(row(el("strong", "", maskSecrets(member.name)), castButton(member)))
        if (member.name !== member.localId) item.append(el("p", "", maskSecrets(member.localId)))
        body.append(item)
      }
    }
    body.append(el("h3", "", tr("包内资源 · {0}", pack.resources?.length ?? 0)))
    for (const resource of pack.resources ?? []) {
      const item = el("article", "tavern-pack-resource")
      const exportOne = button(tr("导出资源"), undefined, "tavern-pack-export-resource")
      exportOne.onclick = () => exportFile(resource)
      const kind = kinds[resource.kind] ?? maskSecrets(resource.kind)
      const info = [kind, maskSecrets(resource.path)]
      if (resource.entries) info.push(tr("条目映射 · {0}", resource.entries))
      const head = row(el("strong", "", maskSecrets(resource.localId)), exportOne)
      if (resource.kind === "castCard") head.append(castButton(resource))
      item.append(head, el("p", "", info.join(" · ")))
      if (resource.issues?.length) item.append(issues(resource.issues))
      body.append(item)
    }

    function castButton(source: PackMember | PackResource) {
      const member = "name" in source
      const cast = packCast(pack, source.localId, member)
      const create = button(cast.label, undefined, member ? "tavern-pack-member-create" : "tavern-pack-cast")
      const adopt = async () => {
        try {
          const message = await cast.create(dialog, updateShelf)
          if (dialog.open) detail(pack, versions, pending)
          return message
        } catch (error) {
          await load(ref, pending)
          throw error
        }
      }
      create.onclick = () => {
        if (cast.retry) return run(adopt)
        const style = member ? "primary tavern-pack-member-confirm" : "primary tavern-pack-cast-confirm"
        const note = member
          ? tr("只为选中的清单成员创建独立角色，不复制素材或其他成员。切换玩法包版本不会覆盖新角色。")
          : tr("只用选中的角色卡创建独立角色，不会复制包内其他资源。切换玩法包版本不会覆盖新角色。")
        confirm(button(tr("确认创建"), undefined, style), note, adopt, source)
      }
      return create
    }

    function confirm(
      accept: HTMLButtonElement,
      note: string,
      task: PackAction,
      source?: PackResource | PackMember,
    ) {
      const cancel = button(tr("取消"))
      cancel.onclick = () => detail(pack, versions, pending)
      accept.onclick = () => {
        if (body.contains(accept)) void run(task)
      }
      show(el("strong", "", title + " · " + versionLabel(pack)), el("p", "", maskSecrets(pack.externalPackId)))
      if (source) {
        const name = "name" in source ? source.name : source.localId
        const caption = "path" in source ? source.path : source.localId
        body.append(el("strong", "", maskSecrets(name)))
        if (caption !== name) body.append(el("p", "", maskSecrets(caption)))
      }
      body.append(el("p", "", note), row(cancel, accept))
      cancel.focus()
    }

    function exportFile(resource?: PackResource) {
      confirm(
        button(tr("确认导出"), undefined, "primary"),
        tr("原文件和包内资源可能含有隐私信息。导出时不会遮挡，请妥善保存并在分享前检查。"),
        async () => {
          const saved = resource
            ? await service.TavernExportPackResource(ref, resource.localId)
            : await service.TavernExportPack(ref)
          if (!dialog.open) return
          detail(pack, versions, pending)
          if (saved) return tr("文件已保存")
        },
        resource,
      )
    }

    async function withdraw() {
      // Retry an unanswered removal only against the very same revision of this version.
      const id =
        pending &&
        pending.expected.domainId === availability.domainId &&
        pending.expected.revision === availability.revision
          ? pending.id
          : requestID()
      try {
        await service.TavernRemovePack(ref, availability, id)
      } catch (error) {
        const code = error instanceof Error ? error.message : String(error)
        await load(ref, code.startsWith("tavern/pack-") ? undefined : { id, expected: availability })
        throw error
      } finally {
        // A lost acknowledgement can still mean the version was withdrawn.
        await refreshChat()
      }
      await load(ref)
    }
  }

  void run(() => load())
}
