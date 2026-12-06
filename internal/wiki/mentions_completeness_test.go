package wiki_test

import (
	"testing"

	"homa/internal/inventory"
	"homa/internal/wiki"
)

// TestMentionRegistryCoversAllInventoryEntityTypes enforces the rule that every
// Entity type known to the inventory must be registered in the Wiki mentionable
// registry with both resolution and autocomplete search.
func TestMentionRegistryCoversAllInventoryEntityTypes(t *testing.T) {
	t.Parallel()

	svc := wiki.NewService(nil, wiki.WithMentionables(wiki.AllEntityMentionables(nil, nil, nil)...))
	registry := svc.MentionRegistry()

	for _, entityType := range inventory.AllEntityTypes() {
		key := string(entityType)
		spec, ok := registry.Lookup(key)
		if !ok {
			t.Errorf("inventory Entity type %q is missing from the Wiki mentionable registry", key)
			continue
		}
		if spec.DisplayName == "" {
			t.Errorf("mentionable type %q must declare a non-empty DisplayName", key)
		}
		if spec.Resolve == nil {
			t.Errorf("mentionable type %q must provide a Resolve function", key)
		}
		if spec.Search == nil {
			t.Errorf("mentionable type %q must provide a Search function", key)
		}
	}

	if pageSpec, ok := registry.Lookup(wiki.MentionTypePage); !ok || pageSpec.Resolve == nil || pageSpec.Search == nil {
		t.Errorf("Wiki Page type %q must be registered with Resolve and Search", wiki.MentionTypePage)
	}
}
