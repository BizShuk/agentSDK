package laya

import "github.com/bizshuk/agentsdk/provider"

var _ provider.Decider = (*DecisionProvider)(nil)

func init() {
	provider.Register(provider.Entry{
		Name: "laya",
		Metadata: provider.Metadata{
			Label:      "Laya",
			Note:       "local system one classifier; keyless by default",
			APIKeyEnv:  []string{APIKeyEnvVar},
			BaseURLEnv: BaseURLEnvVar,
		},
		NewDecider: func(cfg provider.ResolvedConfig) (provider.Decider, error) {
			return NewDecider(cfg)
		},
		Catalog: DefaultCatalog,
	})
}
