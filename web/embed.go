// Package web embeds the built frontend into the binary.
package web

import (
	"embed"
	"io/fs"
)

// dist is produced by Vite. The Makefile creates it before any Go command, so
// that the backend also compiles without a frontend build.
//
//go:embed all:dist
var dist embed.FS

// Dist returns the built frontend, rooted at its index.html.
func Dist() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err) // "dist" is a constant, valid path
	}
	return sub
}
