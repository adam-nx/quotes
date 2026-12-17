// Package quotes anchors the module root. The only thing living here is
// the embed of qa-report.md: go:embed patterns can't reach above the
// file's directory, so the repo root is the one package that can embed a
// root-level document. internal/web imports it and serves the report at
// /qa.
package quotes

import _ "embed"

// QAReport is the qa audit write-up (qa-report.md), rendered as html on
// the /qa page.
//
//go:embed qa-report.md
var QAReport string
