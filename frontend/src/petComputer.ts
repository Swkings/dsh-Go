import { api } from "./api"
import { tr } from "./i18n"
import { maskSecrets } from "./privacy"
import { el } from "./ui"

export type PetComputer = {
  id: string
  name: string
  until: number
  connect: () => ReturnType<typeof api.connectPetComputer>
}

export async function preparePetComputer(data: unknown, current: () => boolean): Promise<PetComputer | undefined> {
  const { id, connection, ticket, until } = (data ?? {}) as Record<string, unknown>
  if (
    typeof id !== "string" || !/^[0-9a-f]{16}$/.test(id) ||
    typeof connection !== "string" || !connection ||
    typeof ticket !== "string" || !ticket ||
    typeof until !== "number" || !Number.isSafeInteger(until) || Date.now() >= until
  ) return
  // Android can deliver the event before the Activity resumes. Never queue
  // a host switch behind an editor or a different confirmation.
  if (document.hidden) {
    await new Promise<void>(resolve => {
      const wake = () => {
        clearTimeout(timer)
        document.removeEventListener("visibilitychange", wake)
        resolve()
      }
      const timer = setTimeout(wake, until - Date.now())
      document.addEventListener("visibilitychange", wake)
    })
  }
  const ready = () => current() && Date.now() < until && !document.hidden && !document.querySelector("dialog[open]")
  if (!ready() || (await api.promptConnection()) !== connection || !ready()) return
  const peer = (await api.savedComputers()).find(item => item.id === id)
  if (!ready() || !peer) return
  return {
    name: maskSecrets(peer.name),
    id,
    until,
    connect() {
      // Flushing the old host's drafts may outlive the user's selection.
      if (!ready()) throw new Error("gateway/pair-changed")
      return api.connectPetComputer(ticket, id)
    },
  }
}

export function showPetComputer(dialog: HTMLDialogElement, peer: PetComputer) {
  dialog.append(el("p", "", tr("桌宠中选择的电脑")), el("code", "", "#" + peer.id), " ", el("bdi", "", peer.name))
  const expire = () => dialog.close()
  const timer = setTimeout(expire, peer.until - Date.now())
  document.addEventListener("visibilitychange", expire)
  dialog.addEventListener("close", () => {
    clearTimeout(timer)
    document.removeEventListener("visibilitychange", expire)
  }, { once: true })
}
