// Package apidoc embeds the OpenAPI contract into the binary via go:embed, so
// the running server can serve its own spec at /openapi.yaml with no external
// files to ship or path to misconfigure. The spec becomes part of the binary at
// compile time.
package apidoc

import _ "embed"

//go:embed openapi.yaml
var OpenAPISpec []byte
