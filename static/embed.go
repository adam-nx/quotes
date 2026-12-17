// Package static embeds the vendored frontend assets (stylesheet, htmx, and
// the small app.js glue) so the binary has no cdn dependency at runtime.
package static

import "embed"

// FS is the embedded frontend asset filesystem, served under /static/.

//go:embed style.css app.js htmx.min.js
var FS embed.FS
