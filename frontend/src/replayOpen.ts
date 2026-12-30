import { Events } from "@wailsio/runtime"
import {
  DiscardOpenedProfile,
  DiscardSharedAttachments,
} from "../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import { api } from "./api"
import { tr } from "./i18n"
import { readSharedDocuments } from "./sharedDocuments"
import { readSharedPhotos } from "./sharedPhotos"
import { reviewSharedText, type AppendSharedText } from "./shareText"
import { mountProfile } from "./tools/profile"
import { mountReplay } from "./tools/replay"
import { button, el, modal, notify } from "./ui"

function openError(error: unknown) {
  const code = error instanceof Error ? error.message : String(error)
  if (code === "dsh/disconnected" || code === "profile/stale")
    return tr("这是主机设置文件。请连接目标主机后重新打开。")
  if (code === "share/too-large") return tr("文件内容超过大小限制。")
  if (code === "share/newer") return tr("请更新应用后再打开此文件。")
  return tr("无法读取此文件。请选择有效的 .dshgo 对话回放或主机设置文件。")
}

function sharePrompt(kind: string) {
  if (kind === "mixed")
    return [
      tr("分享的附件"),
      tr("预览附件"),
      tr(
        "在本机读取图片和文档？最多 9 个，合计 400 MiB。PNG 和 JPEG 将重新编码，最长边不超过 2560 像素。文档单个最大 200 MiB，JSON 最大 4 MiB，文本预览合计 4 MiB。勾选确认后仅加入草稿。",
      ),
    ]
  if (kind === "documents")
    return [
      tr("分享的文档"),
      tr("预览文档"),
      tr(
        "在本机读取 TXT、MD、CSV、JSON、PDF 或 Office 文档？最多 9 个，每个 200 MiB，合计 400 MiB。仅预览合计 4 MiB 以内的文本，JSON 单个最大 4 MiB。确认后仅加入草稿。",
      ),
    ]
  if (kind === "photos")
    return [
      tr("分享的图片"),
      tr("预览图片"),
      tr(
        "在本机读取分享的 PNG 或 JPEG 图片？图片会重新编码并缩小到最长边 2560 像素以内。确认后才会加入新对话草稿，不会自动发送。",
      ),
    ]
  if (kind === "text")
    return [
      tr("分享的文字"),
      tr("预览文字"),
      tr("在本机预览分享的文字？确认后才会追加到新对话草稿，不会打开链接或发送消息。"),
    ]
  const title = tr("打开 .dshgo 文件")
  return [title, title, tr("在本机读取此文件？对话可直接回放。主机设置需另行预览和确认。不会上传文件或发送消息。")]
}

// A replay can open offline. Draft imports wait for a manually selected
// host and a second confirmation before changing its local new-chat draft.
export function watchReplayOpen(
  busy: () => boolean,
  target: () => { host: string; generation: number } | undefined,
  append: AppendSharedText,
  incoming?: () => void,
) {
  let check = 0
  let pending = ""
  let postponed = ""
  let review: { id: string; dialog: HTMLDialogElement; generation?: number } | undefined
  const afterDialog = () => queueMicrotask(show)

  function show() {
    if (review?.generation !== undefined && review.generation !== target()?.generation) review.dialog.close()
    if (!pending || busy() || document.hidden || (pending === postponed && !target())) return
    const other = document.querySelector("dialog[open]")
    if (other) {
      other.addEventListener("close", afterDialog, { once: true })
      return
    }
    const id = pending
    pending = ""
    const kind = id.split(":", 1)[0]
    const text = kind === "text"
    const images = kind === "photos" || kind === "mixed"
    const docs = kind === "documents" || kind === "mixed"
    const attachments = docs || images
    const wait = (text || attachments) && !target()
    const [title, label, message] = sharePrompt(kind)
    const dialog = modal(title)
    review = { id, dialog }
    const body = el("section")
    const actions = el("div", "tool-row")
    const cancel = button(tr("取消"))
    const open = button(wait ? tr("连接后再预览") : label, undefined, "primary")
    actions.append(cancel, open)
    body.append(el("p", "", wait ? tr("请先手动连接目标主机。切到后台将丢弃本次分享。") : message), actions)
    dialog.append(body)
    let decided = false
    let profile = false
    let stop: (() => void) | undefined
    dialog.addEventListener("close", () => {
      stop?.()
      const inbox = id.includes(":ios-")
      if ((inbox && (!decided || !wait)) || (attachments && decided && !wait))
        void DiscardSharedAttachments(id).catch(() => {})
      if (profile) void DiscardOpenedProfile(id).catch(() => {})
      if (review?.dialog === dialog) review = undefined
      if (!decided && !inbox) void api.resolveReplay(id, false).catch(() => {})
    })
    cancel.onclick = () => dialog.close()
    open.onclick = async () => {
      if (decided || review?.dialog !== dialog || !dialog.open || document.hidden) return
      decided = true
      if (wait) {
        pending = postponed = id
        dialog.close()
        return
      }
      body.textContent = tr("正在读取分享内容…")
      const owner = target()
      if (attachments) {
        if (!owner || busy()) return dialog.close()
        review.generation = owner.generation
      }
      try {
        const file = await api.resolveReplay(id, true)
        if (!dialog.open || review?.dialog !== dialog) {
          if (file?.photoCount || file?.documentCount) void DiscardSharedAttachments(id).catch(() => {})
          if (file?.profile) void DiscardOpenedProfile(id).catch(() => {})
          return
        }
        if (file && ((file.text && text) || (file.photoCount && images) || (file.documentCount && docs))) {
          const current = () =>
            dialog.open &&
            review?.dialog === dialog &&
            !busy() &&
            !document.hidden &&
            !!owner &&
            owner.generation === target()?.generation
          if (!owner || !current()) return dialog.close()
          review.generation = owner.generation
          const photos = file.photoCount ? await readSharedPhotos(id, file.photoCount, current) : []
          const documents = file.documentCount ? await readSharedDocuments(id, file.documentCount, current) : []
          if (!current()) return dialog.close()
          reviewSharedText(
            body,
            owner.host,
            file.text ?? "",
            current,
            append,
            () => dialog.close(),
            photos,
            documents,
          )
        } else if (file?.profile) {
          if (!owner || owner.generation !== target()?.generation || busy()) {
            void DiscardOpenedProfile(id).catch(() => {})
            body.textContent = tr("这是主机设置文件。请连接目标主机后重新打开。")
            return
          }
          review.generation = owner.generation
          profile = true
          body.replaceChildren()
          stop = mountProfile(body, owner.host, id)
        } else if (file?.replay) {
          stop = mountReplay(body, file.replay)
        }
      } catch (error) {
        if (!dialog.open || review?.dialog !== dialog) return
        if (!text && !attachments) body.textContent = openError(error)
        else if (error instanceof Error && error.message === "share/private")
          body.textContent = tr("草稿可能含有凭据或私密链接，已停止导入。")
        else if (attachments && error instanceof Error && error.message === "share/too-many")
          body.textContent = tr("每条消息最多添加 9 个附件。")
        else if (docs && error instanceof Error && error.message === "share/json-limit")
          body.textContent = tr("单个 JSON 文档不能超过 4 MiB。")
        else if (attachments && error instanceof Error && error.message === "share/too-large")
          body.textContent = tr("单张图片最大 20 MiB，单个文件最大 200 MiB，附件合计最大 400 MiB。")
        else if (docs)
          body.textContent = tr(
            "无法读取本次分享。请检查附件访问权限，仅选择 PNG、JPEG、UTF-8 文本、PDF、DOCX、XLSX 或 PPTX。",
          )
        else if (images) body.textContent = tr("图片读取失败。请仅分享 PNG 或 JPEG 图片。")
        else if (error instanceof Error && error.message === "share/too-large")
          body.textContent = tr("分享的文字不能超过 20 万字符。")
        else body.textContent = tr("无法添加分享的文字，请重新分享。")
      } finally {
        if (review?.dialog === dialog && review.generation === undefined) review = undefined
      }
    }
    dialog.showModal()
  }

  async function refresh() {
    const turn = ++check
    try {
      const id = await api.pendingReplay()
      if (turn !== check || id === review?.id) return
      review?.dialog.close()
      pending = id
      if (id) incoming?.()
      show()
    } catch (error) {
      if (turn === check) notify(openError(error))
    }
  }

  // Subscribe first: a warm arrival can race the cold-start lookup.
  Events.On("mobile:replay", () => {
    incoming?.()
    return refresh()
  })
  document.addEventListener("visibilitychange", show)
  return Object.assign(show, { ready: refresh() })
}
