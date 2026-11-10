// Package api embeds the OpenAPI contract (openapi.yaml), the source of truth
// for the public REST API.
package api

import _ "embed"

// OpenAPISpec is the raw OpenAPI 3.1 document.
//
//go:embed openapi.yaml
var OpenAPISpec []byte
