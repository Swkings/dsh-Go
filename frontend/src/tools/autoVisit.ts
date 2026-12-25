import { tr } from "../i18n"
import { el } from "../ui"
import { row } from "./common"
import type { Run, Sheet, modelForm } from "./porchForms"
import { act, failure, hint, profile, type State } from "./porchView"
import { publicationScope } from "./whale"

type Model = ReturnType<typeof modelForm>
const pace = (days: number) =>
  days === 0
    ? tr("只在我派她去时")
    : days === 1
      ? tr("每天")
      : days === 3
        ? tr("每 3 天")
        : days === 7
          ? tr("每周")
          : tr("每 {0} 天", days)

function editPace(sheet: Sheet, state: State, run: Run) {
  const days = state.visitDays ?? 0
  const menu = el("select")
  menu.setAttribute("aria-label", tr("串门节奏"))
  const fixed = [0, 1, 3, 7]
  for (const n of fixed) menu.add(new Option(pace(n), String(n)))
  menu.add(new Option(tr("自定义"), "custom"))
  menu.value = fixed.includes(days) ? String(days) : "custom"
  const label = el("label", "porch-field", tr("间隔天数（2–30）"))
  const input = el("input")
  input.type = "number"
  input.min = "2"
  input.max = "30"
  input.required = true
  input.value = menu.value === "custom" ? String(days) : "2"
  label.append(input)
  label.hidden = menu.value !== "custom"
  menu.onchange = () => {
    label.hidden = menu.value !== "custom"
    if (!label.hidden) input.focus()
  }
  sheet.show(
    menu,
    label,
    hint(tr("只在本机保存天数。更改节奏会停用本页自动串门。")),
    row(
      act(tr("取消"), () => sheet.dialog.close()),
      act(
        tr("保存"),
        () => {
          if (!label.hidden && !input.reportValidity()) return
          const next = label.hidden ? Number(menu.value) : input.valueAsNumber
          if (next === days) sheet.dialog.close()
          else run("pace", { fishId: state.fishId, days: next })
        },
        "primary",
      ),
    ),
  )
}

export const automaticNotice = () =>
  tr("将收发信件并自动回应结契请求，可能新增邻居。到期后最多出发一次，新邻居也可能收到开场信。")
const allowed = (s: State) => !!s.card && !s.hidden && !s.hostingPending && !!s.visitDays

// Authorize the exact form the user reviewed. The DOM may also be changed
// without an input event by the WebView's password manager.
function consent(state: State, model: Model) {
  const channel = model.read()
  if (!channel) return
  const { fishId, visitDays: days } = state
  const card = JSON.stringify(state.card)
  return (now: State) => {
    const current = model.read()
    if (
      allowed(now) &&
      now.fishId === fishId &&
      now.visitDays === days &&
      JSON.stringify(now.card) === card &&
      current?.endpoint === channel.endpoint &&
      current.model === channel.model &&
      current.key === channel.key
    )
      return { fishId, days, channel, consent: true }
  }
}
export type AutoConsent = NonNullable<ReturnType<typeof consent>>

export function paceSettings(
  state: State,
  active: boolean,
  model: Model,
  open: (label: string) => Sheet,
  run: Run,
  start: (sheet: Sheet, accepted: AutoConsent) => void,
) {
  const days = state.visitDays ?? 0
  const title = tr("串门节奏")
  const section = el("section", "porch-settings tool-card")
  section.append(
    row(
      el("strong", "", title),
      act(pace(days), () => editPace(open(title), state, run)),
    ),
  )
  if (active) return section
  if (state.card && !state.hidden && !state.hostingPending)
    section.append(hint(tr("保存节奏不会自动出发。请在本页单独授权。")))
  if (!allowed(state)) return section
  const label = tr("启用本页自动串门")
  function review() {
    const sheet = open(label)
    sheet.show(
      el("strong", "", tr("外出名片") + " · " + pace(days)),
      profile(state.card!),
      ...publicationScope(state),
      hint(tr("仅在本页启用时、回到前台或确认收发信件时检查。离开门廊即停用。")),
      hint(automaticNotice()),
      hint(tr("自己出门时，她会挑最久没见的邻居，随手带一份伴手礼。")),
      model.connection,
      hint(
        tr(
          "模型会收到双方的公开名片文字和礼物，可能产生费用。名片和生成的开场信会加密发给邻居，之后每次回信仍需确认。",
        ),
      ),
      hint(tr("停用后不再检查，已发出的内容无法收回。")),
      row(
        act(tr("取消"), () => sheet.dialog.close()),
        act(
          tr("同意并立即检查"),
          () => {
            const approved = consent(state, model)
            if (!approved) sheet.error.textContent = failure("noModel")
            else start(sheet, approved)
          },
          "primary",
        ),
      ),
    )
  }
  section.append(act(label, review))
  return section
}
