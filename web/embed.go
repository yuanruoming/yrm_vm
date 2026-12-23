package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var embeddedFiles embed.FS

// DistFS returns the embedded Vite build output rooted at dist/.
func DistFS() (fs.FS, error) {
	return fs.Sub(embeddedFiles, "dist")
}
