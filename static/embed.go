// Package static embeds the vendored frontend assets (stylesheet, htmx, the
// small app.js glue, and the favicon) so the binary has no cdn dependency
// at runtime.
package static

import "embed"

// FS is the embedded frontend asset filesystem, served under /static/.

//go:embed style.css app.js htmx.min.js favicon.svg
var FS embed.FS
