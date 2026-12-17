// Package typesafe adapts TypeSafe's System One API (Jev) to provider.Decider.
package typesafe

// APIKeyEnvVar configures the required Bearer token for TypeSafe API.
const APIKeyEnvVar = "TYPESAFE_API_KEY"

// BaseURLEnvVar overrides the TypeSafe base URL.
const BaseURLEnvVar = "TYPESAFE_BASE_URL"

// DefaultBaseURL is TypeSafe's production API origin.
const DefaultBaseURL = "https://api.typesafe.ai"

// DefaultDecisionModel is the default System One model alias.
const DefaultDecisionModel = "jev-latest"
