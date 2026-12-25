//go:build !webdist

package web

import "embed"

//go:embed stub
var stub embed.FS

var files = mustSub(stub, "stub")
