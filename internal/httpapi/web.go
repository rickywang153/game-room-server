package httpapi

import (
	"embed"
	"net/http"

	"github.com/gin-gonic/gin"
)

//go:embed web/index.html web/assets/app.js web/assets/styles.css
var frontendFS embed.FS

var frontendAssets = map[string]string{
	"app.js":     "text/javascript; charset=utf-8",
	"styles.css": "text/css; charset=utf-8",
}

// registerFrontend serves the embedded single-page console. Keeping the assets
// in the Go binary means the demo still runs with one process and no Node.js
// build step.
func registerFrontend(engine *gin.Engine) {
	engine.GET("/", serveIndex)
	engine.GET("/assets/:name", serveAsset)
}

func serveIndex(c *gin.Context) {
	data, err := frontendFS.ReadFile("web/index.html")
	if err != nil {
		writeError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "frontend is unavailable")
		return
	}
	setFrontendHeaders(c)
	c.Header("Cache-Control", "no-cache")
	c.Data(http.StatusOK, "text/html; charset=utf-8", data)
}

func serveAsset(c *gin.Context) {
	name := c.Param("name")
	contentType, ok := frontendAssets[name]
	if !ok {
		c.Status(http.StatusNotFound)
		return
	}

	data, err := frontendFS.ReadFile("web/assets/" + name)
	if err != nil {
		c.Status(http.StatusInternalServerError)
		return
	}
	setFrontendHeaders(c)
	c.Header("Cache-Control", "no-cache")
	c.Data(http.StatusOK, contentType, data)
}

func setFrontendHeaders(c *gin.Context) {
	c.Header("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; script-src 'self'")
	c.Header("Referrer-Policy", "strict-origin-when-cross-origin")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("X-Frame-Options", "DENY")
}
