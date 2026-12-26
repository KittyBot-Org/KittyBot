//go:build !dev

package frontend

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestHandlerCachingAndGzip(t *testing.T) {
	js := strings.Repeat("console.log('hello world');\n", 200)
	h, err := handlerFor(fstest.MapFS{
		"index.html":           {Data: []byte("<!doctype html><title>app</title>" + strings.Repeat(" ", 600))},
		"_nuxt/entry.abc12.js": {Data: []byte(js)},
		"favicon.png":          {Data: []byte("\x89PNG....")},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	do := func(path string, hdr map[string]string) *http.Response {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Result()
	}

	res := do("/_nuxt/entry.abc12.js", map[string]string{"Accept-Encoding": "gzip, br"})
	if res.Header.Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Fatalf("asset cache-control = %q", res.Header.Get("Cache-Control"))
	}
	if res.Header.Get("Content-Encoding") != "gzip" {
		t.Fatal("asset not gzipped")
	}
	if !strings.Contains(res.Header.Get("Content-Type"), "javascript") {
		t.Fatalf("content-type = %q", res.Header.Get("Content-Type"))
	}
	zr, err := gzip.NewReader(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(zr)
	if string(body) != js {
		t.Fatal("gzip body mismatch")
	}

	etag := res.Header.Get("ETag")
	if res := do("/_nuxt/entry.abc12.js", map[string]string{"If-None-Match": etag}); res.StatusCode != http.StatusNotModified {
		t.Fatalf("conditional request = %d, want 304", res.StatusCode)
	}

	// Unknown routes fall back to the app shell, which must be revalidated.
	res = do("/guilds/1/settings", nil)
	if res.StatusCode != http.StatusOK || res.Header.Get("Cache-Control") != "no-cache" {
		t.Fatalf("spa fallback: %d %q", res.StatusCode, res.Header.Get("Cache-Control"))
	}
	if b, _ := io.ReadAll(res.Body); !strings.Contains(string(b), "<title>app</title>") {
		t.Fatal("spa fallback did not serve index.html")
	}

	// Files that don't exist aren't pages.
	for _, missing := range []string{"/robots.txt", "/_nuxt/old.js", "/.well-known/thing", "/fonts/nope.woff2"} {
		if res := do(missing, nil); res.StatusCode != http.StatusNotFound {
			t.Errorf("%s = %d, want 404", missing, res.StatusCode)
		}
	}

	// Already-compressed formats are served as-is.
	if res := do("/favicon.png", map[string]string{"Accept-Encoding": "gzip"}); res.Header.Get("Content-Encoding") != "" {
		t.Fatal("png should not be gzipped")
	}
}

func TestHandlerHead(t *testing.T) {
	h, err := handlerFor(fstest.MapFS{
		"index.html":  {Data: []byte("<!doctype html><head><title>app</title></head><body></body>")},
		"favicon.png": {Data: []byte("\x89PNG....")},
	}, func(r *http.Request) []byte {
		return []byte(`<meta property="og:url" content="` + r.URL.Path + `">`)
	})
	if err != nil {
		t.Fatal(err)
	}
	get := func(path string) (*http.Response, string) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		body, _ := io.ReadAll(rec.Result().Body)
		return rec.Result(), string(body)
	}

	res, body := get("/commands")
	if want := `<title>app</title><meta property="og:url" content="/commands"></head>`; !strings.Contains(body, want) {
		t.Fatalf("head tags missing: %s", body)
	}
	_, other := get("/status")
	if !strings.Contains(other, `content="/status"`) {
		t.Fatalf("head tags of /status missing: %s", other)
	}
	if etag := res.Header.Get("ETag"); etag == "" || etag == func() string { r, _ := get("/status"); return r.Header.Get("ETag") }() {
		t.Fatalf("pages with different heads share the ETag %q", etag)
	}
	if _, png := get("/favicon.png"); strings.Contains(png, "og:url") {
		t.Fatal("head tags went into a file")
	}
}
