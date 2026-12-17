package typesafe

import "github.com/bizshuk/agentsdk/provider"

var _ provider.Decider = (*DecisionProvider)(nil)

func init() {
	provider.Register(provider.Entry{
		Name: "typesafe",
		Metadata: provider.Metadata{
			Label:              "TypeSafe",
			Note:               "System One decision models (Jev)",
			APIKeyEnv:          []string{APIKeyEnvVar},
			BaseURLEnv:         BaseURLEnvVar,
			CredentialRequired: true,
		},
		NewDecider: func(cfg provider.ResolvedConfig) (provider.Decider, error) {
			return NewDecider(cfg)
		},
		Catalog: DefaultCatalog,
	})
}
