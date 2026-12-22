package vxpanel

import (
	"compress/gzip"
	"embed"
	"io"
	"io/fs"
	"net/http"
	"strings"
)

//go:embed all:web/dist
var embeddedDist embed.FS

type gzipResponseWriter struct {
	io.Writer
	http.ResponseWriter
}

func (g *gzipResponseWriter) Write(b []byte) (int, error) {
	return g.Writer.Write(b)
}

// SPAHandler returns an http.Handler that serves the embedded Vite/React build
// with immutable caching for hashed /assets/* files and gzip compression,
// falling back to index.html for client-side routes.
func SPAHandler() http.Handler {
	subFS, err := fs.Sub(embeddedDist, "web/dist")
	if err != nil {
		panic("failed to mount embedded web/dist: " + err.Error())
	}
	fileServer := http.FileServer(http.FS(subFS))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cleanPath := strings.TrimPrefix(r.URL.Path, "/")
		if cleanPath == "" {
			cleanPath = "index.html"
		}

		// If the static file exists inside web/dist, serve it directly
		if info, err := fs.Stat(subFS, cleanPath); err == nil && !info.IsDir() {
			if strings.HasPrefix(cleanPath, "assets/") {
				// Vite content-hashes files under /assets/*, so browsers can cache them permanently.
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			} else if cleanPath == "index.html" {
				w.Header().Set("Cache-Control", "no-cache")
			}
			compressible := strings.HasSuffix(cleanPath, ".js") ||
				strings.HasSuffix(cleanPath, ".css") ||
				strings.HasSuffix(cleanPath, ".html") ||
				strings.HasSuffix(cleanPath, ".svg") ||
				strings.HasSuffix(cleanPath, ".json")
			if compressible && strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
				w.Header().Set("Content-Encoding", "gzip")
				w.Header().Add("Vary", "Accept-Encoding")
				w.Header().Del("Content-Length")
				gz := gzip.NewWriter(w)
				defer gz.Close()
				fileServer.ServeHTTP(&gzipResponseWriter{Writer: gz, ResponseWriter: w}, r)
				return
			}
			fileServer.ServeHTTP(w, r)
			return
		}

		// Otherwise fall back to index.html for React Router / SPA paths
		w.Header().Set("Cache-Control", "no-cache")
		r.URL.Path = "/"
		fileServer.ServeHTTP(w, r)
	})
}
