package api

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"

	"github.com/Marcowich0/Shopcom/internal/app"
)

// webApp serves the built app from memory, compressed once.
type webApp struct{ files map[string]webFile }

type webFile struct {
	contentType string
	etag        string
	plain       []byte
	zipped      []byte // nil if compressing does not help
	forever     bool   // the name changes with the content
}

// types that the mime package may not know in a small container.
var webTypes = map[string]string{
	".html": "text/html; charset=utf-8", ".js": "text/javascript; charset=utf-8", ".css": "text/css; charset=utf-8",
	".json": "application/json", ".webmanifest": "application/manifest+json", ".svg": "image/svg+xml", ".png": "image/png",
	".ico": "image/x-icon", ".webp": "image/webp", ".woff2": "font/woff2", ".txt": "text/plain; charset=utf-8",
}

func newWebApp(files fs.FS) (*webApp, error) {
	a := &webApp{files: map[string]webFile{}}
	err := fs.WalkDir(files, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(files, name)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(b)
		f := webFile{contentType: webTypes[path.Ext(name)], etag: `"` + hex.EncodeToString(sum[:12]) + `"`, plain: b}
		if f.contentType == "" {
			f.contentType = mime.TypeByExtension(path.Ext(name))
		}
		if f.contentType == "" {
			f.contentType = "application/octet-stream"
		}
		// Vite puts the files whose names contain a hash in this folder.
		f.forever = strings.HasPrefix(name, "assets/")
		if z := zip(b); len(z) < len(b)*9/10 {
			f.zipped = z
		}
		a.files["/"+name] = f
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("web app: %w", err)
	}
	if _, ok := a.files["/index.html"]; !ok {
		return nil, fmt.Errorf("web app: there is no index.html")
	}
	return a, nil
}

func zip(b []byte) []byte {
	var out bytes.Buffer
	z, _ := gzip.NewWriterLevel(&out, gzip.BestCompression) // the level is valid
	_, _ = z.Write(b)                                       // a buffer does not fail
	_ = z.Close()
	return out.Bytes()
}

// serve answers with a file, or with index.html for the addresses of screens.
func (a *webApp) serve(w http.ResponseWriter, r *http.Request) error {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		return &httpError{http.StatusMethodNotAllowed, app.CodeInvalid, "This address can only be read."}
	}
	f, ok := a.files[r.URL.Path]
	if !ok {
		if path.Ext(r.URL.Path) != "" || strings.HasPrefix(r.URL.Path, "/assets/") {
			return &app.Error{Code: app.CodeNotFound, Message: "There is no such file."}
		}
		f = a.files["/index.html"]
	}
	h := w.Header()
	h.Set("Content-Type", f.contentType)
	h.Set("Vary", "Accept-Encoding")
	if f.forever {
		h.Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		h.Set("Cache-Control", "no-cache") // asks each time whether it changed
	}
	body, etag := f.plain, f.etag
	if f.zipped != nil && takesGzip(r) {
		body, etag = f.zipped, strings.TrimSuffix(f.etag, `"`)+`-gz"`
		h.Set("Content-Encoding", "gzip")
	}
	h.Set("ETag", etag)
	if matchesETag(r.Header.Get("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return nil
	}
	h.Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodGet {
		_, _ = w.Write(body)
	}
	return nil
}

func matchesETag(header, etag string) bool {
	for v := range strings.SplitSeq(header, ",") {
		if strings.TrimPrefix(strings.TrimSpace(v), "W/") == etag {
			return true
		}
	}
	return false
}
