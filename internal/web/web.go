// Package web holds the built UI and the packed CLI. The dist directory is
// filled by the UI build and the cli directory by `make build` (npm pack of
// cli/); only their .gitkeep files are committed so the Go build works
// without them. cli is apart from dist because vite empties dist on build.
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

//go:embed all:cli
var cli embed.FS

// Dist returns the built UI rooted at dist/.
func Dist() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		// fs.Sub only fails for an invalid path, and "dist" is valid.
		panic(err)
	}
	return sub
}

// CLITarball returns the packed CLI (the npm tarball that
// `npx <origin>/cli/slidev-spot.tgz` installs), or nil when the binary was
// built without it.
func CLITarball() []byte {
	b, err := cli.ReadFile("cli/slidev-spot.tgz")
	if err != nil {
		return nil
	}
	return b
}
