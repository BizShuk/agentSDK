// Package laya adapts a local Laya System One server (:8503, /v1/systemone) to
// provider.Decider. The server is keyless by default and auto-routes when model
// is omitted.
package laya

// APIKeyEnvVar is consulted only for a gateway-fronted deployment; the stock
// local server ignores credentials entirely.
const APIKeyEnvVar = "LAYA_API_KEY"

// BaseURLEnvVar overrides the server address without recompiling.
const BaseURLEnvVar = "LAYA_BASE_URL"

// DefaultBaseURL is the local laya-serve HTTP endpoint.
const DefaultBaseURL = "http://localhost:8503"
