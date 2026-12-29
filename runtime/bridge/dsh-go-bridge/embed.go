// Package bridge supplies the original modules to Wails-owned DSH launches.
package bridge

import "embed"

//go:embed lib/native lib/speech.js lib/companion/request-admission.js
//go:embed lib/companion/store.js lib/companion/schema.js lib/companion/state.js lib/companion/recall-selector.js
var Managed embed.FS
