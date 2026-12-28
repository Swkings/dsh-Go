import * as service from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type {
  Character,
  PackCast,
  PackCastRef,
  PackRef,
  PackVersion,
} from "../../bindings/github.com/Swkings/dsh-Go/internal/tavern/models"
import { tr } from "../i18n"
import { maskSecrets } from "../privacy"
import { requestID } from "../requestID"

type Intent = { domain: string; operation: string; receipt?: PackCast; destination?: string }
export type CastShelf = (shelf: Character[], id: string) => void

// Closing the dialog must not turn an unanswered request into another character.
const unresolved = new Map<string, Intent>()

// The manifest and the resource list can both declare the same local ID.
function castKey(ref: PackRef, localID: string, fromManifest: boolean) {
  return JSON.stringify([ref.installedPackId, ref.packVersion, fromManifest, localID])
}

export function packCast(
  pack: PackVersion,
  localID: string,
  fromManifest: boolean,
  binding?: { id: string; previous?: PackCastRef },
) {
  const { ref } = pack
  const key = castKey(ref, localID, fromManifest)
  const prior = unresolved.get(key)
  // Reuse the import request, but only reuse consent for the same link and the same replacement.
  const destination = binding && JSON.stringify([binding.id, binding.previous?.domainId, binding.previous?.operationId])
  const confirmed = !!prior && prior.destination === destination
  const label = !prior
    ? tr("创建独立角色")
    : !prior.receipt
      ? tr("重试创建")
      : prior.receipt.historyPending
        ? tr("确认导入历史")
        : tr("刷新角色架")

  const note = prior
    ? tr("将继续上次的导入。若角色已创建，将使用该角色，不会重复创建。")
    : fromManifest
      ? tr("只为选中的清单成员创建独立角色，不复制素材或其他成员。切换玩法包版本不会覆盖新角色。")
      : tr("只用选中的角色卡创建独立角色，不会复制包内其他资源。切换玩法包版本不会覆盖新角色。")

  async function create(dialog: HTMLDialogElement, update: CastShelf, link?: (ref: PackCastRef) => void) {
    const intent: Intent = prior ?? { domain: pack.availability.domainId, operation: requestID() }
    intent.destination = destination
    unresolved.set(key, intent)
    const { domain, operation } = intent
    if (!intent.receipt || intent.receipt.historyPending) {
      try {
        const importCast = fromManifest ? service.TavernImportPackMember : service.TavernImportPackCast
        intent.receipt = await importCast(ref, localID, domain, operation)
      } catch (error) {
        const code = error instanceof Error ? error.message : String(error)
        if (!intent.receipt && code.startsWith("tavern/pack-") && code !== "tavern/pack-storage") {
          unresolved.delete(key)
          throw error
        }
        const recorded = await service.TavernReadPackCast(domain, operation).catch(() => null)
        if (recorded) intent.receipt = recorded
        if (!intent.receipt) return tr("角色创建结果尚未确认。重试会沿用同一次操作。")
      }
    }

    if (!dialog.open) return
    const receipt = intent.receipt
    if (
      receipt.domainId !== domain ||
      receipt.operationId !== operation ||
      castKey(receipt.ref, receipt.localCastId, receipt.fromManifest) !== key
    ) {
      unresolved.delete(key)
      throw new Error("tavern/pack-operation-conflict")
    }
    const shelf = await service.TavernShelf().catch(() => null)
    if (!dialog.open) return
    const created = shelf?.find(entry => entry.card.id === receipt.characterId)
    const history = receipt.historyPending ? tr("导入历史尚未确认。") : ""
    if (!shelf || !created) return [tr("暂时无法在角色架核对新角色，请刷新角色架。"), history].join(" ").trim()
    update(shelf, receipt.characterId)
    if (!receipt.historyPending) {
      unresolved.delete(key)
      link?.({ domainId: domain, operationId: operation })
    }
    return [tr("已创建独立角色「{0}」。", maskSecrets(created.card.name)), history].join(" ").trim()
  }

  return { label, note, retry: !!prior, confirmed, create }
}
