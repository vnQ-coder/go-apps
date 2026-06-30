package ginhttp

import (
	"context"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
)

// requestIDKey is the gin.Context key under which the requestID middleware
// stores the per-request correlation ID.
const requestIDKey = "request_id"

// errorEnvelope is the single, uniform error shape every failing endpoint
// returns. A stable envelope means clients write ONE error parser, not one per
// route. The code is a machine-readable token; message is human-facing.
type errorEnvelope struct {
	Error errorBody `json:"error"`
}

type errorBody struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	RequestID string `json:"request_id,omitempty"`
}

// respondError writes the uniform error envelope. It pulls the request ID from
// the context so clients can quote it in bug reports and we can grep logs.
func respondError(c *gin.Context, status int, code, msg string) {
	c.JSON(status, errorEnvelope{Error: errorBody{
		Code:      code,
		Message:   msg,
		RequestID: c.GetString(requestIDKey),
	}})
}

// atoiDefault parses a query param, falling back to def on empty/invalid input.
func atoiDefault(s string, def int) int {
	if s == "" {
		return def
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return def
	}
	return n
}

// contextWithTimeout derives a bounded context from the request context so a
// slow dependency (e.g. a Mongo ping) can't hang the handler forever.
func contextWithTimeout(c *gin.Context, d time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(c.Request.Context(), d)
}

// swaggerUIHTML is a minimal Swagger UI page that loads our /openapi.yaml from
// the unpkg CDN. Same approach as the stdlib version — zero build step, the UI
// is just two CDN assets pointed at our spec.
const swaggerUIHTML = `<!DOCTYPE html>
<html lang="en">
<head>
  <meta charset="UTF-8">
  <title>Todo API (Gin) — Docs</title>
  <link rel="stylesheet" href="https://unpkg.com/swagger-ui-dist@5/swagger-ui.css">
</head>
<body>
  <div id="swagger-ui"></div>
  <script src="https://unpkg.com/swagger-ui-dist@5/swagger-ui-bundle.js"></script>
  <script>
    window.ui = SwaggerUIBundle({ url: "/openapi.yaml", dom_id: "#swagger-ui" });
  </script>
</body>
</html>`
