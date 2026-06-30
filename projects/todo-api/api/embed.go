// Package apidoc embeds the OpenAPI contract into the binary so the service can
// serve it at runtime (at /openapi.yaml) without shipping the file separately.
package apidoc

import _ "embed"

// OpenAPISpec is the raw bytes of the OpenAPI 3.0 contract.
//
//go:embed openapi.yaml
var OpenAPISpec []byte
