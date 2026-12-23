package mockllm

import _ "embed"

// ReplayOpenAPIYAML embeds the Replay Suite OpenAPI 3.1.0 specification (served at /replay/openapi.yaml and /openapi.yaml).
//
//go:embed replay/openapi.yaml
var ReplayOpenAPIYAML []byte

// RecordOpenAPIYAML embeds the Record Suite OpenAPI 3.1.0 specification (served at /record/openapi.yaml).
//
//go:embed record/openapi.yaml
var RecordOpenAPIYAML []byte
