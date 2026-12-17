// Package apidocs serves the gateway's embedded OpenAPI documentation.
package apidocs

import (
	"embed"
	"io"
	"net/http"
	"time"
)

//go:embed openapi.json ui/index.html ui/docs.css ui/docs.js ui/icon.svg ui/vendor/*
var files embed.FS

// Handler serves only the documentation page, its local assets and the spec.
func Handler() http.Handler {
	assets := map[string]struct{ file, contentType string }{
		"/docs":                             {"ui/index.html", "text/html; charset=utf-8"},
		"/docs/":                            {"ui/index.html", "text/html; charset=utf-8"},
		"/docs/openapi.json":                {"openapi.json", "application/json"},
		"/docs/assets/docs.css":             {"ui/docs.css", "text/css; charset=utf-8"},
		"/docs/assets/docs.js":              {"ui/docs.js", "text/javascript; charset=utf-8"},
		"/docs/assets/icon.svg":             {"ui/icon.svg", "image/svg+xml"},
		"/docs/assets/swagger-ui.css":       {"ui/vendor/swagger-ui.css", "text/css; charset=utf-8"},
		"/docs/assets/swagger-ui-bundle.js": {"ui/vendor/swagger-ui-bundle.js", "text/javascript; charset=utf-8"},
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		asset, ok := assets[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		file, err := files.Open(asset.file)
		if err != nil {
			http.Error(w, "documentation unavailable", http.StatusInternalServerError)
			return
		}
		defer file.Close()
		reader, ok := file.(io.ReadSeeker)
		if !ok {
			http.Error(w, "documentation unavailable", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", asset.contentType)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data:; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'")
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeContent(w, r, asset.file, time.Time{}, reader)
	})
}
