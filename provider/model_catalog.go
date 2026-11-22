package provider

import (
	"context"
)

// CatalogSource names where a ModelCatalog's specs came from.
type CatalogSource string

const (
	CATALOG_SOURCE_LIVE   CatalogSource = "live"
	CATALOG_SOURCE_STATIC CatalogSource = "static"
)

// ModelCatalog is the discovery answer for one provider entry.
// LiveErr carries why the live lookup was skipped or failed when Source is
// static; it is nil when no client on the entry can enumerate models.
type ModelCatalog struct {
	Specs   []ModelSpec
	Source  CatalogSource
	LiveErr error
}

// ListModels returns the entry's model catalog. A live listing is merged
// with the bundled Entry.Catalog; it does not replace it.
//
//   - live ids come first. A known id keeps the spec the lister returned
//     (adapters already attach bundled metadata). An unknown id with no
//     capabilities inherits the capability of the surface that listed it.
//   - every bundled id the live list omitted is appended, including models
//     on a capability the live list also reported. MiniMax /v1/models can
//     name H3 and still leave Hailuo, image, and speech to the bundle.
//   - the bundle is the whole list when no client can enumerate models, the
//     client will not build, or the live call fails.
func (e Entry) ListModels(ctx context.Context, o Options) ModelCatalog {
	var static []ModelSpec
	if e.Catalog != nil {
		static = e.Catalog()
	}
	lister, surface, err := e.openLister(o)
	if err != nil {
		return ModelCatalog{Specs: static, Source: CATALOG_SOURCE_STATIC, LiveErr: err}
	}
	if lister == nil {
		return ModelCatalog{Specs: static, Source: CATALOG_SOURCE_STATIC}
	}
	live, err := lister.ListModels(ctx)
	if err != nil {
		return ModelCatalog{Specs: static, Source: CATALOG_SOURCE_STATIC, LiveErr: err}
	}
	return ModelCatalog{Specs: overlayLive(live, static, surface), Source: CATALOG_SOURCE_LIVE}
}

// openLister builds whichever client on the entry can enumerate models live
// and reports the capability of that surface. The chat surface is preferred;
// an audio-only entry falls back to its speech or transcribe client.
func (e Entry) openLister(o Options) (ModelLister, Capability, error) {
	var (
		client  any
		surface Capability
		err     error
	)
	switch {
	case e.Supports(CAPABILITY_CHAT):
		surface = CAPABILITY_CHAT
		client, err = New(e.Name, o)
	case e.Supports(CAPABILITY_SPEECH):
		surface = CAPABILITY_SPEECH
		client, err = NewSpeech(e.Name, o)
	case e.Supports(CAPABILITY_TRANSCRIBE):
		surface = CAPABILITY_TRANSCRIBE
		client, err = NewTranscriber(e.Name, o)
	default:
		return nil, "", nil
	}
	if err != nil {
		return nil, surface, err
	}
	lister, _ := client.(ModelLister)
	return lister, surface, nil
}

// overlayLive unions the live listing with the bundled catalog. Live order
// is kept, and bundled ids the listing omitted are appended. A live id never
// removes a bundled id.
func overlayLive(live, static []ModelSpec, surface Capability) []ModelSpec {
	known := make(map[string]ModelSpec, len(static))
	for _, spec := range static {
		known[spec.ID] = spec
	}
	out := make([]ModelSpec, 0, len(live)+len(static))
	listed := make(map[string]bool, len(live)+len(static))
	for _, spec := range live {
		if len(spec.Capabilities) == 0 {
			if base, ok := known[spec.ID]; ok && len(base.Capabilities) > 0 {
				spec = base
			} else if _, ok := known[spec.ID]; !ok {
				spec.Capabilities = []Capability{surface}
			}
		}
		listed[spec.ID] = true
		out = append(out, spec)
	}
	for _, spec := range static {
		if listed[spec.ID] || len(spec.Capabilities) == 0 {
			continue
		}
		out = append(out, spec)
	}
	return out
}
