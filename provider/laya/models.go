package laya

import "github.com/bizshuk/agentsdk/provider"

// DefaultCatalog returns the bundled Laya checkpoint catalog.
func DefaultCatalog() []provider.ModelSpec {
	textDecision := func(id string) provider.ModelSpec {
		return provider.ModelSpec{
			ID:               id,
			Family:           "laya",
			Capabilities:     []provider.Capability{provider.CAPABILITY_DECISION},
			InputModalities:  []provider.Modality{provider.MODALITY_TEXT},
			OutputModalities: []provider.Modality{provider.MODALITY_TEXT},
		}
	}
	return []provider.ModelSpec{
		textDecision("english"),
		textDecision("multilingual"),
		textDecision("fin"),
	}
}
