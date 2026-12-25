import { createHash } from "node:crypto"
import { fileURLToPath } from "node:url"
import { defineConfig, type Plugin } from "vite"
import wails from "@wailsio/runtime/plugins/vite"

// file:/// rawfiles cannot rely on module CORS or fetch(). Inline the single
// Vite entry and bind CSP to those exact bytes. No transport listener is used.
function ohosPage(): Plugin {
  return {
    name: "dsh-ohos-page",
    enforce: "post",
    generateBundle: {
      order: "post",
      handler(_, bundle) {
        const page = bundle["index.html"]
        const scripts = Object.values(bundle).filter(item => item.type === "chunk")
        const style = Object.values(bundle).find(item => item.fileName.endsWith(".css"))
        if (
          page?.type !== "asset" ||
          typeof page.source !== "string" ||
          scripts.length !== 1 ||
          style?.type !== "asset"
        )
          this.error("Expected one local entry, one script and one stylesheet")
        const script = scripts[0]
        if (script.imports.length || script.dynamicImports.length) this.error("Unexpected external module")
        const js = script.code.replace(/\r\n?/g, "\n").replace(/<\/script/gi, "<\\/script")
        const css = String(style.source).replace(/<\/style/gi, "<\\/style")
        const hash = createHash("sha256").update(js).digest("base64")
        const policy =
          "default-src 'none'; base-uri 'none'; form-action 'none'; script-src 'sha256-" +
          hash +
          "'; style-src 'unsafe-inline'; img-src data: blob:; font-src data:"
        page.source = page.source
          .replace("<head>", '<head><meta http-equiv="Content-Security-Policy" content="' + policy + '">')
          .replace(
            /<script type="module"[^>]* src="[^"]+"><\/script>/,
            () => '<script type="module">' + js + "</script>",
          )
          .replace(/<link rel="stylesheet"[^>]* href="[^"]+"[^>]*>/, () => "<style>" + css + "</style>")
        delete bundle[script.fileName]
        delete bundle[style.fileName]
        if (Object.keys(bundle).length !== 1 || !page.source.includes(js) || !page.source.includes(css))
          this.error("The HarmonyOS WebView must be self-contained")
      },
    },
  }
}

export default defineConfig(({ command, mode }) => {
  if (mode === "ohos") {
    if (command !== "build") throw new Error("The HarmonyOS target only supports offline builds")
    return {
      base: "./",
      publicDir: false,
      resolve: {
        alias: [
          {
            find: /^@wailsio\/runtime$/,
            replacement: fileURLToPath(new URL("./src/ohos.ts", import.meta.url)),
          },
        ],
      },
      build: {
        outDir: "../bin/.ohos/web",
        emptyOutDir: true,
        target: "es2022",
        modulePreload: false,
        cssCodeSplit: false,
        assetsInlineLimit: Number.MAX_SAFE_INTEGER,
        rolldownOptions: { output: { codeSplitting: false } },
      },
      plugins: [ohosPage()],
    }
  }
  return {
    server: {
      host: "127.0.0.1",
      port: Number(process.env.WAILS_VITE_PORT) || 9245,
      strictPort: true,
    },
    build: {
      rolldownOptions: {
        output: {
          codeSplitting: {
            groups: [
              { name: "wails", test: /[\\/](bindings|node_modules[\\/]@wailsio[\\/]runtime)[\\/]/ },
              { name: "markdown", test: /node_modules[\\/](marked|dompurify)[\\/]/ },
              { name: "icons", test: /node_modules[\\/]lucide[\\/]/ },
            ],
          },
        },
      },
    },
    plugins: [wails("./bindings")],
  }
})
