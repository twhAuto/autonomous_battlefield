// Resolves the model choices shared by the API and worker binaries.
package config

import (
	_ "embed"
	"fmt"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents"
)

//go:embed model-catalog.yaml
var modelCatalog string

// Only model choices and the default model come from the catalog. Provider and
// runtime constrain which profiles may use the entry.
type catalogEntry struct {
	Provider     string               `yaml:"provider"`
	Runtime      string               `yaml:"runtime"`
	Model        string               `yaml:"model"`
	ModelOptions []agents.ModelOption `yaml:"modelOptions"`
}

func resolveCatalogProfiles(configured []agents.ModelProfile) ([]agents.ModelProfile, error) {
	var catalog map[string]catalogEntry
	decoder := yaml.NewDecoder(strings.NewReader(modelCatalog))
	decoder.KnownFields(true)
	if err := decoder.Decode(&catalog); err != nil {
		return nil, fmt.Errorf("decode model catalog: %w", err)
	}

	profiles := slices.Clone(configured)
	for i := range profiles {
		p := &profiles[i]
		if p.CatalogProfile == "" {
			continue // Inline settings also support installed workers during an upgrade.
		}
		entry, ok := catalog[p.CatalogProfile]
		if !ok {
			return nil, fmt.Errorf("ai profile %q: unknown catalogProfile %q", p.ID, p.CatalogProfile)
		}
		if err := entry.apply(p); err != nil {
			return nil, fmt.Errorf("ai profile %q: catalogProfile %q: %w", p.ID, p.CatalogProfile, err)
		}
	}
	return profiles, nil
}

func (entry catalogEntry) apply(p *agents.ModelProfile) error {
	if p.Model != "" || p.ModelOptions != nil {
		return fmt.Errorf("cannot combine a catalog reference with model or modelOptions")
	}
	if p.Provider != entry.Provider || p.Runtime != entry.Runtime {
		return fmt.Errorf("requires provider %q and runtime %q", entry.Provider, entry.Runtime)
	}
	if len(entry.ModelOptions) == 0 {
		return fmt.Errorf("missing model options")
	}
	if !listsModel(entry.ModelOptions, entry.Model) {
		return fmt.Errorf("default model must be a listed ID")
	}
	p.Model, p.ModelOptions = entry.Model, entry.ModelOptions
	return nil
}

func listsModel(options []agents.ModelOption, id string) bool {
	return slices.ContainsFunc(options, func(o agents.ModelOption) bool { return o.ID == id })
}
