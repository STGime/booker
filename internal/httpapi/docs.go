package httpapi

import (
	"embed"
	"html/template"
	"net/http"

	"github.com/STGime/booker/packages/brand"
)

// The API documentation: Swagger UI over /v1/openapi.json, served from
// this server (no third-party CDN: the reader's browser talks to us only).
// Swagger UI is Apache-2.0, see docs/LICENSE and docs/NOTICE.
//
//go:embed docs/swagger-ui-bundle.js docs/swagger-ui.css
var docsFiles embed.FS

var docsPage = template.Must(template.New("docs").Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.}} API</title>
<link rel="stylesheet" href="/v1/docs/swagger-ui.css">
<style>body{margin:0}.swagger-ui .topbar{display:none}</style>
</head>
<body>
<div id="docs"></div>
<script src="/v1/docs/swagger-ui-bundle.js"></script>
<script src="/v1/docs/init.js"></script>
</body>
</html>
`))

// init.js is a file of its own so the page needs no inline script.
const docsInit = `window.ui = SwaggerUIBundle({
  url: "/v1/openapi.json",
  dom_id: "#docs",
  deepLinking: true,
  persistAuthorization: false,
  validatorUrl: null,
  tryItOutEnabled: false,
  defaultModelsExpandDepth: 0
});
`

func (a *API) docs(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "public, max-age=300")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	// only our own files; "Try it out" calls this API
	h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'")
	_ = docsPage.Execute(w, brand.Get().Name)
}

func (a *API) docsAsset(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("file")
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	switch name {
	case "init.js":
		h.Set("Content-Type", "text/javascript; charset=utf-8")
		h.Set("Cache-Control", "public, max-age=300")
		_, _ = w.Write([]byte(docsInit))
		return
	case "swagger-ui-bundle.js":
		h.Set("Content-Type", "text/javascript; charset=utf-8")
	case "swagger-ui.css":
		h.Set("Content-Type", "text/css; charset=utf-8")
	default:
		http.NotFound(w, r)
		return
	}
	b, err := docsFiles.ReadFile("docs/" + name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	h.Set("Cache-Control", "public, max-age=86400")
	_, _ = w.Write(b)
}
