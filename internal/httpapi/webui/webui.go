// Package webui embeds the generated Nuxt single-page application.
package webui

import "embed"

// Dist holds the generated frontend build.
//
//go:embed all:dist
var Dist embed.FS
