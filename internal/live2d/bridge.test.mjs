import assert from "node:assert/strict"
import { readFileSync } from "node:fs"
import test from "node:test"
import { runInNewContext } from "node:vm"

test("the stage sends no model diagnostics and accepts commands only from the initial parent port", () => {
  const listeners = {}, events = [], commands = []
  const parent = {}, port = { postMessage: event => events.push(JSON.parse(JSON.stringify(event))) }
  const window = {
    stage: { command: message => commands.push(message) },
    addEventListener: (name, handler) => { listeners[name] = handler },
  }
  runInNewContext(readFileSync(new URL("./bridge.js", import.meta.url), "utf8"), { window, parent })
  const emit = data => window.DshCompanion.postMessage(JSON.stringify(data))
  emit({type: "ready", probe: "hidden"})
  const attach = { data: "dsh:live2d", ports: [port] }
  listeners.message({ ...attach, source: {} })
  assert.equal(port.onmessage, undefined)
  listeners.message({ ...attach, source: parent })
  const other = {}
  listeners.message({ ...attach, source: parent, ports: [other] })
  assert.equal(other.onmessage, undefined)
  emit({type: "quality", value: 1})
  emit({type: "touch", zone: "head", kind: "pat", path: "hidden"})
  emit({type: "error", message: "hidden"})
  assert.deepEqual(events, [{type:"ready"}, {type:"touch", zone:"head", kind:"pat"}, {type:"error"}])
  port.onmessage({data:{type:"adapt"}})
  port.onmessage({data:{type:"quiet"}})
  assert.deepEqual(commands, [{type:"quiet"}])
})
