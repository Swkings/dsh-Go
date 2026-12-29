// Compare exact SemVer versions only. The Host can also report a specifier,
// file path or unversioned bundle, none of which implies an update.
function semver(value: string) {
  const match =
    /^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(?:-([0-9a-zA-Z-]+(?:\.[0-9a-zA-Z-]+)*))?(?:\+[0-9a-zA-Z-]+(?:\.[0-9a-zA-Z-]+)*)?$/.exec(
      value,
    )
  if (!match) return
  const pre = match[4]?.split(".") ?? []
  if (pre.some(part => /^0\d+$/.test(part))) return
  return { core: match.slice(1, 4), pre }
}

function compare(a: string, b: string) {
  const left = /^\d+$/.test(a)
  const right = /^\d+$/.test(b)
  if (left !== right) return left ? -1 : 1
  if (left && a.length !== b.length) return a.length - b.length
  return a === b ? 0 : a < b ? -1 : 1
}

export function newerVersion(listed: string, installed: string) {
  const a = semver(listed),
    b = semver(installed)
  if (!a || !b) return false
  for (let i = 0; i < 3; i++) {
    const delta = compare(a.core[i], b.core[i])
    if (delta) return delta > 0
  }
  if (!a.pre.length || !b.pre.length) return !a.pre.length && !!b.pre.length
  for (let i = 0; i < Math.min(a.pre.length, b.pre.length); i++) {
    const delta = compare(a.pre[i], b.pre[i])
    if (delta) return delta > 0
  }
  return a.pre.length > b.pre.length
}
