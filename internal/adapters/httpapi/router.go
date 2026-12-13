// Package httpapi exposes the application service as the JSON HTTP API.
package httpapi

import (
	_ "embed"
	"log/slog"
	"net/http"
	"path"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/danielbanariba/cuestionarios-ia-go/internal/app"
)

// MaxBodyBytes is the largest accepted request body.
const MaxBodyBytes = 64 << 10

// openapiYAML is a byte-for-byte copy of docs/openapi.yaml (go:embed cannot reach
// outside the package); TestEmbeddedOpenAPIMatchesDocs keeps the two in sync.
//
//go:embed openapi.yaml
var openapiYAML []byte

const docsHTML = `<!doctype html>
<html lang="es">
<head>
  <meta charset="utf-8">
  <title>cuestionarios-ia-go - API</title>
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <link rel="stylesheet" href="https://unpkg.com/swagger-ui-dist@5/swagger-ui.css">
</head>
<body>
  <div id="swagger-ui"></div>
  <script src="https://unpkg.com/swagger-ui-dist@5/swagger-ui-bundle.js"></script>
  <script>
    window.onload = function () {
      window.ui = SwaggerUIBundle({ url: "/api/v1/openapi.yaml", dom_id: "#swagger-ui" });
    };
  </script>
</body>
</html>
`

// Options configures the router.
type Options struct {
	// CORSOrigins lists the allowed origins; empty means no CORS headers at all.
	CORSOrigins []string
	Logger      *slog.Logger
	// WebDir, when set, is the built frontend served for every non-API GET.
	WebDir string
}

// NewRouter builds the Gin engine with every route, middleware and error handler.
func NewRouter(svc *app.Service, opts Options) *gin.Engine {
	log := opts.Logger
	if log == nil {
		log = slog.Default()
	}
	r := gin.New()
	r.RedirectTrailingSlash = false
	r.RedirectFixedPath = false
	r.HandleMethodNotAllowed = false
	// Forwarded headers are honoured only from private networks (a reverse proxy
	// in front of the API); a public client cannot spoof its rate-limit identity
	// with X-Forwarded-For.
	if err := r.SetTrustedProxies([]string{
		"127.0.0.0/8", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "::1/128", "fc00::/7",
	}); err != nil {
		panic("httpapi: invalid trusted proxies: " + err.Error())
	}
	r.Use(recovery(log), requestLog(log), cors(opts.CORSOrigins), bodyLimit(MaxBodyBytes))

	h := &handler{svc: svc, log: log}
	api := r.Group("/api/v1")
	api.GET("/health", h.health)
	api.GET("/openapi.yaml", func(c *gin.Context) { c.Data(http.StatusOK, "application/yaml", openapiYAML) })
	api.POST("/lessons", h.createLesson)
	api.GET("/lessons", h.listLessons)
	api.GET("/lessons/:id", h.getLesson)
	api.POST("/lessons/:id/quizzes", h.requestQuiz)
	api.GET("/lessons/:id/quizzes", h.listQuizzes)
	api.GET("/quizzes/:id", h.getQuiz)
	api.POST("/quizzes/:id/attempts", h.submitAttempt)
	r.GET("/api/docs", func(c *gin.Context) { c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(docsHTML)) })

	var web http.Handler
	if opts.WebDir != "" {
		web = spaHandler(opts.WebDir)
	}
	r.NoRoute(func(c *gin.Context) {
		method, p := c.Request.Method, c.Request.URL.Path
		if web != nil && (method == http.MethodGet || method == http.MethodHead) && !strings.HasPrefix(p, "/api/") {
			web.ServeHTTP(c.Writer, c.Request)
			return
		}
		writeError(c, http.StatusNotFound, codeNotFound, "La ruta solicitada no existe.", nil)
	})
	return r
}

// spaHandler serves files that exist under dir and falls back to index.html so
// client-side routes such as /lecciones/:id survive a page reload. http.Dir
// rejects paths that escape dir.
func spaHandler(dir string) http.Handler {
	root := http.Dir(dir)
	files := http.FileServer(root)
	index := filepath.Join(dir, "index.html")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if f, err := root.Open(path.Clean("/" + r.URL.Path)); err == nil {
			st, statErr := f.Stat()
			_ = f.Close()
			if statErr == nil && !st.IsDir() {
				files.ServeHTTP(w, r)
				return
			}
		}
		http.ServeFile(w, r, index)
	})
}
