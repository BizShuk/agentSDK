package typesafe

import "github.com/bizshuk/agentsdk/provider"

// DefaultCatalog returns the bundled TypeSafe System One model catalog.
func DefaultCatalog() []provider.ModelSpec {
	return []provider.ModelSpec{
		{
			ID:               DefaultDecisionModel,
			Family:           "jev",
			Capabilities:     []provider.Capability{provider.CAPABILITY_DECISION},
			InputModalities:  []provider.Modality{provider.MODALITY_TEXT},
			OutputModalities: []provider.Modality{provider.MODALITY_TEXT},
		},
	}
}
