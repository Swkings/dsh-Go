// Wails ships separate dist/ and types/ trees without a create subpath export.
declare module "*/@wailsio/runtime/dist/create.js" {
  const Create: typeof import("@wailsio/runtime").Create
  export = Create
}
