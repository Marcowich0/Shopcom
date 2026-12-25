// Package web embeds the built web app for the Go server.
//
// The real app, web/dist from `npm run build`, is embedded with `-tags webdist`. Without
// the tag it is a page that says so, and `go build` and `go test` work without Node.
package web

import "io/fs"

// Files returns the files of the app, with index.html at the top.
func Files() fs.FS { return files }

func mustSub(f fs.FS, dir string) fs.FS {
	sub, err := fs.Sub(f, dir)
	if err != nil {
		panic(err) // only for an invalid name
	}
	return sub
}
