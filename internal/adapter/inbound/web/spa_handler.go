package web

import (
	"bytes"
	"embed"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"path/filepath"
	"strings"
)

//go:embed all:static
var embeddedStatic embed.FS

// SPAHandler serves embedded frontend static files with index.html fallback for client-side routing.
type SPAHandler struct {
	staticFS fs.FS
}

// NewSPAHandler creates an SPAHandler backed by embedded static files.
func NewSPAHandler() *SPAHandler {
	sub, err := fs.Sub(embeddedStatic, "static")
	if err != nil {
		return &SPAHandler{staticFS: embeddedStatic}
	}
	return &SPAHandler{staticFS: sub}
}

// NewSPAHandlerWithFS creates an SPAHandler backed by a custom fs.FS (for testing).
func NewSPAHandlerWithFS(staticFS fs.FS) *SPAHandler {
	return &SPAHandler{staticFS: staticFS}
}

func (h *SPAHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	cleanPath := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")

	if strings.HasPrefix(cleanPath, "api/") || cleanPath == "api" ||
		strings.HasPrefix(cleanPath, "health/") || cleanPath == "health" {
		http.NotFound(w, r)
		return
	}

	if cleanPath != "" {
		if info, err := fs.Stat(h.staticFS, cleanPath); err == nil && !info.IsDir() {
			if data, readErr := fs.ReadFile(h.staticFS, cleanPath); readErr == nil {
				if ct := mime.TypeByExtension(filepath.Ext(cleanPath)); ct != "" {
					w.Header().Set("Content-Type", ct)
				}
				http.ServeContent(w, r, cleanPath, info.ModTime(), bytes.NewReader(data))
				return
			}
		}
	}

	indexData, err := fs.ReadFile(h.staticFS, "index.html")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(indexData)
}
