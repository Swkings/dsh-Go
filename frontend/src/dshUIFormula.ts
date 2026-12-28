// SPDX-FileCopyrightText: 2026 Fei2411 and the DS Bot contributors
// SPDX-License-Identifier: Apache-2.0
// Adapted from dsh_ui_plugin_formula.dart (chat live cards). See THIRD_PARTY_NOTICES.md.

type Expression = (x: number) => number
type Operator = (a: number, b: number) => number
type Builtin = [number, number, (...values: number[]) => number]

const invalid = Symbol()
function finite(value: number) {
  if (!Number.isFinite(value)) throw invalid
  return value
}

const functions = new Map<string, Builtin>([
  ["abs", [1, 1, Math.abs]],
  ["min", [2, 8, Math.min]],
  ["max", [2, 8, Math.max]],
  ["clamp", [3, 3, (value, lo, hi) => (lo <= hi ? Math.max(lo, Math.min(hi, value)) : NaN)]],
  ["sqrt", [1, 1, Math.sqrt]],
  ["pow", [2, 2, Math.pow]],
  ["exp", [1, 1, Math.exp]],
  ["ln", [1, 1, Math.log]],
  ["log", [1, 1, a => Math.log(a) / Math.LN10]],
  ["sin", [1, 1, Math.sin]],
  ["cos", [1, 1, Math.cos]],
  ["tan", [1, 1, Math.tan]],
  ["asin", [1, 1, Math.asin]],
  ["acos", [1, 1, Math.acos]],
  ["atan", [1, 1, Math.atan]],
  ["atan2", [2, 2, Math.atan2]],
  ["hypot", [2, 2, (a, b) => Math.sqrt(a * a + b * b)]],
  ["floor", [1, 1, Math.floor]],
  ["ceil", [1, 1, Math.ceil]],
  ["sign", [1, 1, Math.sign]],
  [
    "round",
    [
      1,
      2,
      (a, digits = 0) => {
        if (!Number.isInteger(digits) || digits < 0 || digits > 6) return NaN
        const scale = 10 ** digits
        // Dart rounds negative ties away from zero.
        return (Math.sign(a) * Math.round(Math.abs(a) * scale)) / scale
      },
    ],
  ],
])
const comparisons = new Map<string, Operator>([
  ["<=", (a, b) => +(a <= b)],
  [">=", (a, b) => +(a >= b)],
  ["==", (a, b) => +(a === b)],
  ["!=", (a, b) => +(a !== b)],
  ["<", (a, b) => +(a < b)],
  [">", (a, b) => +(a > b)],
])
const sums = new Map<string, Operator>([
  ["+", (a, b) => a + b],
  ["-", (a, b) => a - b],
])
const products = new Map<string, Operator>([
  ["*", (a, b) => a * b],
  ["/", (a, b) => a / b],
  [
    "%",
    (a, b) => {
      const remainder = a % b
      return remainder < 0 ? remainder + Math.abs(b) : remainder
    },
  ],
])

function tokenize(source: string) {
  if (!source.length || source.length > 256) throw invalid
  const token =
    /[ \t\n\r]+|(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:[eE][+-]?[0-9]+)?|data(?:\.[A-Za-z_]\w*|\[[0-9]{1,6}\])+|[A-Za-z_]\w*|<=|>=|==|!=|[<>+*/%^(),-]/y
  const tokens: string[] = []
  while (token.lastIndex < source.length) {
    const match = token.exec(source)
    if (!match) throw invalid
    if (match[0].trim() && tokens.push(match[0]) > 128) throw invalid
  }
  return tokens
}

// Resolve only JSON fields, once per data snapshot. A missing or nonnumeric
// value fails when evaluated so a false branch in if(...) can still use it.
function read(data: unknown, word: string): Expression {
  const path = word.match(/[A-Za-z_]\w*|[0-9]+/g)!
  if (path.length > 1) path.shift()
  if (path.length > 16) throw invalid
  for (const part of path) {
    const index = /^\d/.test(part)
    if (!data || typeof data !== "object" || (Array.isArray(data) && !index)) return () => finite(NaN)
    data = Object.getOwnPropertyDescriptor(data, index ? Number(part) : part)?.value
  }
  const n =
    typeof data === "number" || typeof data === "boolean"
      ? Number(data)
      : typeof data === "string" && /^[+-]?(?:\d+(?:\.\d*)?|\.\d+)(?:[eE][+-]?\d+)?$/.test(data.trim())
        ? Number(data)
        : NaN
  return () => finite(n)
}

function parse(tokens: string[], data: unknown, variable?: "x") {
  let at = 0
  function take(token: string) {
    if (tokens[at] !== token) return false
    at++
    return true
  }

  function expression(depth: number): Expression {
    const left = sum(depth + 1)
    const compare = comparisons.get(tokens[at])
    if (!compare) return left
    at++
    const right = sum(depth + 1)
    return x => compare(left(x), right(x))
  }

  function series(ops: Map<string, Operator>, next: (depth: number) => Expression) {
    return (depth: number) => {
      let current = next(depth)
      while (true) {
        const op = ops.get(tokens[at])
        if (!op) return current
        at++
        const left = current
        const right = next(depth)
        current = x => finite(op(left(x), right(x)))
      }
    }
  }
  const sum = series(sums, series(products, unary))

  // Signs bind looser than powers, and powers associate to the right.
  function unary(depth: number): Expression {
    if (++depth > 16) throw invalid
    if (take("+")) return unary(depth)
    if (take("-")) {
      const inner = unary(depth)
      return x => -inner(x)
    }
    const left = atom(depth)
    if (!take("^")) return left
    const right = unary(depth)
    return x => finite(left(x) ** right(x))
  }

  function atom(depth: number): Expression {
    if (take("(")) {
      const inner = expression(depth)
      if (!take(")")) throw invalid
      return inner
    }
    const word = tokens[at++]
    if (!word) throw invalid
    if (/^[.\d]/.test(word)) {
      const n = finite(Number(word))
      return () => n
    }
    if (!/^[A-Za-z_]/.test(word)) throw invalid
    if (word === variable) return x => finite(x)
    if (word === "pi") return () => Math.PI
    if (word === "e") return () => Math.E
    const fn = functions.get(word)
    if (!take("(")) {
      if (fn || word === "if") throw invalid
      return read(data, word)
    }
    const args = [expression(depth)]
    while (take(",")) {
      if (args.length === 8) throw invalid
      args.push(expression(depth))
    }
    if (!take(")")) throw invalid
    if (word === "if" && args.length === 3) return x => (args[0](x) ? args[1](x) : args[2](x))
    if (!fn || args.length < fn[0] || args.length > fn[1]) throw invalid
    return x => finite(fn[2](...args.map(arg => arg(x))))
  }

  const expr = expression(0)
  if (at !== tokens.length) throw invalid
  return expr
}

function checked<T>(run: () => T) {
  try {
    return run()
  } catch (error) {
    if (error !== invalid) throw error
    return null
  }
}

// Invalid syntax discards a curve. An undefined result only interrupts it at x.
export function compileFormula(source: string, data: unknown, variable?: "x") {
  const expr = checked(() => parse(tokenize(source), data, variable))
  return expr && ((x = 0) => checked(() => expr(x)))
}
