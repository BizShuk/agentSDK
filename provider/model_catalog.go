package provider

import (
	"context"
	"slices"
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

// ListModels returns the entry's model catalog, live first. The upstream
// listing is authoritative for every capability it reports; the bundled
// Entry.Catalog fills two gaps only:
//
//   - the whole list, when no client can enumerate models, the client will
//     not build (missing credential, bad base URL), or the live call fails;
//   - capabilities the listing endpoint does not cover at all (MiniMax lists
//     chat models only, so its image / video / speech specs come from the
//     bundled catalog).
//
// A live id the bundled catalog does not know carries no capabilities from
// the adapter; it inherits the capability of the surface that listed it so a
// chat picker can still offer a newly published chat model.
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

// overlayLive applies the two fill rules ListModels documents.
func overlayLive(live, static []ModelSpec, surface Capability) []ModelSpec {
	known := make(map[string]bool, len(static))
	for _, spec := range static {
		known[spec.ID] = true
	}
	out := make([]ModelSpec, 0, len(live)+len(static))
	listed := make(map[string]bool, len(live))
	covered := map[Capability]bool{}
	for _, spec := range live {
		if len(spec.Capabilities) == 0 && !known[spec.ID] {
			spec.Capabilities = []Capability{surface}
		}
		listed[spec.ID] = true
		for _, capability := range spec.Capabilities {
			covered[capability] = true
		}
		out = append(out, spec)
	}
	for _, spec := range static {
		if listed[spec.ID] || len(spec.Capabilities) == 0 {
			continue
		}
		if slices.ContainsFunc(spec.Capabilities, func(c Capability) bool { return covered[c] }) {
			continue
		}
		out = append(out, spec)
	}
	return out
}
