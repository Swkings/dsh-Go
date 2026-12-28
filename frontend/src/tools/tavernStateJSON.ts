// WebKit and ArkWeb may lack JSON.parse context.source and JSON.rawJSON.
// Use numeric indexes instead of string sentinels, which can collide with saved text.
const token = /"(?:[^"\\]|\\.)*"|-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?/g

export class StateNumber {
  constructor(readonly raw: string) {}

  toString() {
    return this.raw
  }
}

export function parseStateJSON(json: string): unknown {
  const numbers: StateNumber[] = []
  const indexed = json.replace(token, raw =>
    raw.startsWith('"') ? raw : String(numbers.push(new StateNumber(raw)) - 1),
  )
  return JSON.parse(indexed, (_, v) => (typeof v === "number" ? numbers[v] : v))
}

export function stateJSON(value: unknown, indent = 0) {
  const numbers: string[] = []
  const indexed = JSON.stringify(
    value,
    (_, v) => (v instanceof StateNumber || typeof v === "number" ? numbers.push(String(v)) - 1 : v),
    indent,
  )
  return indexed.replace(token, raw => (raw.startsWith('"') ? raw : numbers[Number(raw)]))
}
