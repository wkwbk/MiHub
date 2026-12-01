package web

import "embed"

// DistFS embeds the compiled Vite frontend bundle under dist/.
//
//go:embed all:dist
var DistFS embed.FS
