// Package web carries the built browser view into the binary.
//
// The React app lives in this directory; `make web` builds it into dist/,
// which is committed so that `go build` and `go install` need no Node. The
// gateway serves dist/index.html for every page and dist/assets/ as is.
package web

import (
	"embed"
	"fmt"
	"io/fs"
)

//go:embed all:dist
var built embed.FS

// Dist is the built view, rooted so that "index.html" is at the top.
func Dist() fs.FS {
	sub, err := fs.Sub(built, "dist")
	if err != nil {
		panic(fmt.Sprintf("web: embedded dist is unusable: %v", err))
	}
	return sub
}

// Index is the one document every page of the view is.
func Index() []byte {
	b, err := fs.ReadFile(Dist(), "index.html")
	if err != nil {
		panic(fmt.Sprintf("web: embedded dist has no index.html: %v", err))
	}
	return b
}
