package mockllm

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

//go:embed all:web/dist
var embeddedWebDist embed.FS

func init() {
	embeddedWebUIHandlerFn = func() http.Handler {
		sub, err := fs.Sub(embeddedWebDist, "web/dist")
		if err != nil {
			return nil
		}
		fileServer := http.FileServer(http.FS(sub))
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			clean := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
			if clean == "" || clean == "." {
				clean = "index.html"
			}
			if _, statErr := fs.Stat(sub, clean); statErr == nil {
				fileServer.ServeHTTP(w, r)
				return
			}
			// SPA fallback to index.html
			r2 := r.Clone(r.Context())
			r2.URL.Path = "/"
			fileServer.ServeHTTP(w, r2)
		})
	}
}
