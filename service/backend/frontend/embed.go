//go:build !dev

package frontend

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"
)

//go:embed all:dist
var distEmbed embed.FS

func Dist() (fs.FS, error) {
	return fs.Sub(distEmbed, "dist")
}

// asset is one embedded file, prepared once at startup.
type asset struct {
	data []byte
	gz   []byte // gzip-compressed copy for text assets; nil when not worth it
	etag string
}

// compressible lists the extensions worth gzipping (images/fonts are already compressed).
var compressible = map[string]bool{
	".html": true, ".js": true, ".mjs": true, ".css": true, ".json": true,
	".svg": true, ".txt": true, ".xml": true, ".map": true, ".webmanifest": true,
}

func Handler() (http.Handler, error) {
	root, err := Dist()
	if err != nil {
		return nil, err
	}
	return handlerFor(root)
}

// handlerFor serves a built Nuxt app from root with ETags, gzip and cache headers.
func handlerFor(root fs.FS) (http.Handler, error) {
	// Embedded files have no modification time, so http.FileServer can't answer
	// conditional requests. Hash and pre-compress everything once instead.
	assets := make(map[string]*asset)
	err := fs.WalkDir(root, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(root, p)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		a := &asset{data: data, etag: `"` + hex.EncodeToString(sum[:8]) + `"`}
		if compressible[strings.ToLower(path.Ext(p))] && len(data) > 512 {
			var buf bytes.Buffer
			zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
			_, _ = zw.Write(data)
			_ = zw.Close()
			if buf.Len() < len(data) {
				a.gz = buf.Bytes()
			}
		}
		assets[p] = a
		return nil
	})
	if err != nil {
		return nil, err
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if name == "" {
			name = "index.html"
		}
		a, ok := assets[name]
		if !ok {
			if d, ok := assets[path.Join(name, "index.html")]; ok {
				name, a = path.Join(name, "index.html"), d
			} else if isFile(name) {
				// Answering with the app shell would pass it off as the missing file, like robots.txt or a script that
				// an update removed.
				http.NotFound(w, r)
				return
			} else {
				// SPA fallback: unknown paths render the app shell.
				name, a = "index.html", assets["index.html"]
			}
		}
		if a == nil {
			http.NotFound(w, r)
			return
		}

		h := w.Header()
		if strings.HasPrefix(name, "_nuxt/") {
			// Content-hashed build output never changes under the same name.
			h.Set("Cache-Control", "public, max-age=31536000, immutable")
		} else if strings.HasPrefix(name, "fonts/") {
			h.Set("Cache-Control", "public, max-age=2592000")
		} else {
			// The app shell must be revalidated so new deploys are picked up.
			h.Set("Cache-Control", "no-cache")
		}
		h.Set("ETag", a.etag)

		body := a.data
		if a.gz != nil {
			h.Add("Vary", "Accept-Encoding")
			if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
				h.Set("Content-Encoding", "gzip")
				body = a.gz
				r.Header.Del("Range") // byte ranges would refer to the compressed body
			}
		}
		http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(body))
	}), nil
}

// isFile reports whether a path asks for a file instead of a page. No page has a dot in its last part.
func isFile(name string) bool {
	return strings.HasPrefix(name, "_nuxt/") || strings.HasPrefix(name, ".well-known/") || strings.Contains(path.Base(name), ".")
}
