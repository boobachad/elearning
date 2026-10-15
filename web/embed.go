package web

import "embed"

// DistFS embeds the built Vite SPA assets from web/dist for single-binary serving.
//
//go:embed all:dist
var DistFS embed.FS
