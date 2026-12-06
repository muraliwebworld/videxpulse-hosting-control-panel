package vxpanel

import (
	"embed"
	"io/fs"
	"net/http"
	"strings"
)

//go:embed all:web/dist
var embeddedDist embed.FS

// SPAHandler returns an http.Handler that serves the embedded Vite/React build
// and falls back to index.html for client-side routes.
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
			fileServer.ServeHTTP(w, r)
			return
		}

		// Otherwise fall back to index.html for React Router / SPA paths
		r.URL.Path = "/"
		fileServer.ServeHTTP(w, r)
	})
}
