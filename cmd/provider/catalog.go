package provider

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/bizshuk/agentsdk/provider"
)

// Catalog prints the provider's ModelSpec list behind --list-models.
// provider.Entry.ListModels owns the live-first / static-fallback rule; the
// source and any live failure go to stderr so the stdout list stays clean for
// piping.
func Catalog(
	ctx context.Context,
	entry provider.Entry,
	options provider.Options,
	errOut, out io.Writer,
) error {
	label := entry.Name
	catalog := entry.ListModels(ctx, options)
	if catalog.LiveErr != nil {
		fmt.Fprintf(errOut,
			"[provider] %s: live catalog unavailable, using static (%v)\n", label, catalog.LiveErr)
	}
	specs := catalog.Specs
	if len(specs) == 0 {
		fmt.Fprintf(out, "%s: (empty catalog)\n", label)
		return nil
	}
	fmt.Fprintf(out, "%s catalog (%d models, %s):\n", label, len(specs), catalog.Source)
	for _, s := range specs {
		fmt.Fprintf(out,
			"  %-40s capabilities=%s input=%s output=%s family=%s reasoning=%v ctx=%d max=%d\n",
			s.ID,
			JoinCapabilities(s.Capabilities),
			joinModalities(s.InputModalities),
			joinModalities(s.OutputModalities),
			s.Family,
			s.Reasoning,
			s.ContextWindow,
			s.MaxTokens,
		)
	}
	return nil
}

func joinModalities(modalities []provider.Modality) string {
	if len(modalities) == 0 {
		return "(none)"
	}
	names := make([]string, 0, len(modalities))
	for _, modality := range modalities {
		names = append(names, string(modality))
	}
	return strings.Join(names, ",")
}

// JoinCapabilities renders an entry's capability list for error messages.
func JoinCapabilities(capabilities []provider.Capability) string {
	if len(capabilities) == 0 {
		return "(none)"
	}
	names := make([]string, 0, len(capabilities))
	for _, capability := range capabilities {
		names = append(names, string(capability))
	}
	return strings.Join(names, ",")
}
