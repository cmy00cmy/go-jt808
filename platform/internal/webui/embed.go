package webui

import (
	"embed"
	"io/fs"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

//go:embed all:dist
var distFS embed.FS

func setNoCacheHeaders(c *gin.Context) {
	c.Header("Cache-Control", "no-cache, no-store, must-revalidate")
	c.Header("Pragma", "no-cache")
	c.Header("Expires", "0")
}

// RegisterSPA mounts the embedded frontend dist assets onto Gin with SPA history fallback.
func RegisterSPA(r *gin.Engine) {
	sub, err := fs.Sub(distFS, "dist")
	if err != nil {
		return
	}
	fileServer := http.FileServer(http.FS(sub))

	r.NoRoute(func(c *gin.Context) {
		p := c.Request.URL.Path
		if strings.HasPrefix(p, "/api/") || p == "/docs" || p == "/openapi.yaml" {
			c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "not found"})
			return
		}
		cleaned := strings.TrimPrefix(p, "/")
		if strings.HasPrefix(p, "/assets/") {
			if f, err := sub.Open(cleaned); err == nil {
				_ = f.Close()
				c.Header("Cache-Control", "public, max-age=31536000, immutable")
				fileServer.ServeHTTP(c.Writer, c.Request)
				return
			}
			// Never return index.html for missing hashed assets after a deploy.
			c.Status(http.StatusNotFound)
			return
		}
		if cleaned != "" {
			if f, err := sub.Open(cleaned); err == nil {
				_ = f.Close()
				if cleaned == "version.json" || cleaned == "index.html" {
					setNoCacheHeaders(c)
				}
				fileServer.ServeHTTP(c.Writer, c.Request)
				return
			}
		}
		indexBytes, err := fs.ReadFile(sub, "index.html")
		if err != nil {
			c.String(http.StatusNotFound, "frontend not built yet; run cd platform/web && pnpm build")
			return
		}
		setNoCacheHeaders(c)
		c.Data(http.StatusOK, "text/html; charset=utf-8", indexBytes)
	})
}
