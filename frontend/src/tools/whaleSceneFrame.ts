import type { Island } from "./porchView"

// The signed projection and the local private record share the same shape.
// Only the serial and the renderer's nine public traits belong in the frame.
export function sceneData(island?: Island) {
  const dna: Record<string, string> = {}
  for (const key of [
    "theme",
    "layout",
    "windowStyle",
    "whalePalette",
    "whaleAccessory",
    "accentPalette",
    "plantStyle",
    "heroProp",
    "defaultMood",
  ]) {
    const value = island?.dna?.[key]
    if (typeof value === "string" && /^[a-z_]+$/.test(value)) dna[key] = value
  }
  return { serialNo: island?.serialNo ?? null, dna }
}

// This adapter runs inside the opaque-origin frame. The parent transfers a
// dedicated port once. No frame command can invoke a native method.
const adapter = String.raw`
(() => {
  let port, ready = false
  const loaded = new Promise(resolve => {
    window.WhaleIslandBridge = { postMessage(raw) {
      if (JSON.parse(raw).type === "ready") resolve(window.__WHALE_API__)
    }}
  })
  function failed() { port?.postMessage("failed") }
  window.addEventListener("webglcontextlost",failed,true)
  window.addEventListener("pagehide",()=>{
    port?.close()
    window.__WHALE_API__?.dispose()
  },{ once:true })
  window.addEventListener("message", event => {
    if (port || event.source !== parent || event.data !== "dsh:whale" || event.ports.length !== 1) return
    port=event.ports[0]
    if(!document.getElementById("stage"))return failed()
    port.onmessage=async ({data})=>{
      try {
        const scene=await loaded
        if(!ready){
          if(data?.type!=="configure")return
          scene.setHudVisible(false)
          await scene.applyConfig({
            serialNo:data.serialNo,starLit:data.serialNo!==null,dna:data.dna,
            githubId:null,handle:"",daysTogether:1,quality:"balanced",resetCamera:true
          })
          ready=true
          port.postMessage("ready")
        } else if(["night","sunset","morning"].includes(data))scene.setMood(data)
        else if(["overview","whale","plaque"].includes(data))scene.setCamera(data,true)
        else return
        const state=scene.getState()
        port.postMessage(state.mood)
        port.postMessage(state.camera)
      } catch {failed()}
    }
  })
})()
`

export function frameSource(html: string) {
  const nonce = btoa(String.fromCharCode(...crypto.getRandomValues(new Uint8Array(18))))
  const policy =
    "default-src 'none'; base-uri 'none'; form-action 'none'; script-src 'nonce-" +
    nonce +
    "'; style-src 'unsafe-inline'; img-src data: blob:; connect-src data: blob:"
  const script = '<script nonce="' + nonce + '">'
  const guard =
    '<meta http-equiv="Content-Security-Policy" content="' +
    policy +
    '"><style>#hudLayer{display:none!important}</style>'
  // Keep the original single-file bundle intact. Configuration never enters HTML.
  return html
    .replace("<head>", "<head>" + guard)
    .replace("<script>", () => script + adapter + "</script>" + script)
}
