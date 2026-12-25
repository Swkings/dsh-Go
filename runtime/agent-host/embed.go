// Package agenthost carries exactly the files used by service/install.js.
package agenthost

import "embed"

//go:embed bin lib package.json
var Files embed.FS
