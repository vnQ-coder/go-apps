package httpapi

import "net/http"

// handleOpenAPISpec serves the raw OpenAPI YAML contract. Tools (Swagger UI,
// code generators, Postman) fetch this to understand the API.
func (a *api) handleOpenAPISpec(w http.ResponseWriter, r *http.Request) {
	if a.openAPISpec == nil {
		writeError(w, r, http.StatusNotFound, "not_found", "openapi spec not configured")
		return
	}
	w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	_, _ = w.Write(a.openAPISpec)
}

// handleDocs serves an interactive Swagger UI page that renders the spec above.
// It loads Swagger UI from a CDN, so it sets its OWN relaxed Content-Security-
// Policy (the rest of the API has stricter headers).
//
// JS: this is the Go equivalent of mounting `swagger-ui-express` at /docs.
func (a *api) handleDocs(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Security-Policy",
		"default-src 'self'; script-src 'self' 'unsafe-inline' https://unpkg.com; "+
			"style-src 'self' 'unsafe-inline' https://unpkg.com; img-src 'self' data: https:; "+
			"connect-src 'self'")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(swaggerUIHTML))
}

const swaggerUIHTML = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Todo API — Documentation</title>
<link rel="stylesheet" href="https://unpkg.com/swagger-ui-dist/swagger-ui.css">
<style>body{margin:0;background:#fafafa}</style>
</head>
<body>
<div id="swagger-ui"></div>
<script src="https://unpkg.com/swagger-ui-dist/swagger-ui-bundle.js" crossorigin></script>
<script>
  window.ui = SwaggerUIBundle({
    url: '/openapi.yaml',
    dom_id: '#swagger-ui',
    deepLinking: true,
  });
</script>
</body>
</html>`
