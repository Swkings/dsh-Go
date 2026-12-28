import type {
  PackDraftAsset,
  PackDraftPreview,
  PackDraftRequest,
} from "../../bindings/github.com/Swkings/dsh-Go/internal/tavern/models"
import { locale, tr } from "../i18n"
import { maskSecrets } from "../privacy"
import { el } from "../ui"

export function draftReview(
  findings: HTMLElement,
  result: PackDraftPreview,
  request: PackDraftRequest,
  images: PackDraftAsset[],
  history: boolean,
) {
  const numbers = request.changeNumbers
  if (numbers && (result.appliedChanges !== numbers.length || !result.previewId))
    throw new Error("tavern/pack-draft-selection")
  // The bridge reports all resources together. A missing media receipt cannot confirm image export.
  const media = result.media ?? 0
  const books = result.resources - media
  if (media !== images.length || (media && (!result.previewId || books !== request.bookIds?.length)))
    throw new Error("tavern/pack-draft-media")
  if (!result.hasDefinition && !result.resources) throw new Error("tavern/pack-draft-empty")
  if (numbers)
    findings.append(
      el("p", "", numbers.length ? tr("已核对 {0} 项变更", result.appliedChanges) : tr("原始基线（不含变更）")),
    )
  const summary = result.hasDefinition
    ? tr("包含角色的玩法声明")
    : !media
      ? tr("仅包含世界书")
      : books
        ? tr("包含世界书和图片")
        : tr("仅包含图片")
  findings.append(el("strong", "", summary), el("p", "", tr("世界书 {0} 本 · 条目 {1} 条", books, result.entries)))
  if (media) {
    const bytes = images.reduce((total, image) => total + image.size, 0)
    findings.append(
      el("strong", "", tr("随包导出 {0} 张图片 · {1} 字节", media, bytes.toLocaleString(locale()))),
      el("p", "", tr("原图可能包含个人信息。请确认有权分享所选图片，再导出玩法包。")),
    )
  }
  if (result.issues?.includes("schema_roots_required"))
    findings.append(el("p", "", tr("已保留状态定义。未选状态路径，不会生成状态补丁。")))
  if (result.issues?.length)
    findings.append(
      el(
        "p",
        "",
        history || media
          ? tr("预览发现 {0} 个问题。", result.issues.length)
          : tr("问题码 · {0}", maskSecrets(result.issues.join(" · "))),
      ),
    )
}
