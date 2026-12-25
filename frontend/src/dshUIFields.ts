import { maskSecrets } from "./privacy"

// Follow DshUiLimits and DshUiProfile in the original client. An unsupported
// or oversized component leaves the whole fence readable, without losing rows.
export const invalid = Symbol()
export type Data = Record<string, unknown>

export function object(value: unknown): Data {
  if (!value || typeof value !== "object" || Array.isArray(value)) throw invalid
  return value as Data
}

export function items(value: unknown, max: number) {
  const rows: unknown = Array.isArray(value) ? value : object(value).item
  if (!Array.isArray(rows) || !rows.length || rows.length > max) throw invalid
  return rows as unknown[]
}

const numbers = new Intl.NumberFormat("en", { maximumFractionDigits: 2 })
export function text(value: unknown, max = 200) {
  if (typeof value === "number" && Number.isFinite(value))
    return Math.abs(value) >= 10000 ? numbers.format(value) : String(Number(value.toFixed(2)))
  if (typeof value === "boolean") return String(value)
  if (typeof value !== "string" || value.length > max) throw invalid
  // A JSON escape can decode to a credential after the transcript was masked.
  return maskSecrets(value)
}
