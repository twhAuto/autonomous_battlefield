package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/ai"
)

func TestCatalogProfilesPreserveRuntimeSettingsAndInlineProfiles(t *testing.T) {
	inline := ai.ModelProfile{ID: "custom", Provider: "codex-cli", Runtime: "cli", Model: "private-model"}
	configured := []ai.ModelProfile{
		{ID: "custom-claude", Provider: "claude-cli", Runtime: "cli", CatalogProfile: "claude", Enabled: false, MaxSteps: 7},
		{ID: "custom-api", Provider: "openai", Runtime: "api", CatalogProfile: "openai-api", CredentialEnvironmentVariable: "MY_KEY"},
		inline,
	}
	profiles, err := resolveCatalogProfiles(configured)
	if err != nil {
		t.Fatal(err)
	}
	cli, api := profiles[0], profiles[1]
	if cli.ID != "custom-claude" || cli.Enabled || cli.MaxSteps != 7 || cli.Model == "" || !ai.HasModelOption(cli, cli.Model) {
		t.Fatalf("resolved CLI = %+v", cli)
	}
	if got := ai.CanonicalModel(cli, "sonnet"); got == "sonnet" || !ai.HasModelOption(cli, got) {
		t.Errorf("alias resolved to %q", got)
	}
	if api.CredentialEnvironmentVariable != "MY_KEY" || api.Model == "" || !ai.HasModelOption(api, api.Model) {
		t.Fatalf("resolved API = %+v", api)
	}
	if profiles[2].Model != inline.Model || profiles[2].ModelOptions != nil || configured[0].Model != "" {
		t.Fatal("changed inline model or mutated the input")
	}
}

func TestInvalidCatalogReferencesFailAtStartup(t *testing.T) {
	for _, tc := range []struct {
		ref, provider, runtime, model string
		options                       []ai.ModelOption
		want                          string
	}{
		{"unknown", "codex-cli", "cli", "", nil, "unknown catalogProfile"},
		{"codex", "claude-cli", "cli", "", nil, "requires provider"},
		{"codex", "codex-cli", "api", "", nil, "requires provider"},
		{"codex", "codex-cli", "cli", "other", nil, "cannot combine"},
		{"openai-api", "openai", "api", "", []ai.ModelOption{}, "cannot combine"},
	} {
		var raw fileConfig
		raw.AI.Profiles = []ai.ModelProfile{{ID: "bad", Provider: tc.provider, Runtime: tc.runtime, CatalogProfile: tc.ref, Model: tc.model, ModelOptions: tc.options}}
		if _, err := parseModels(raw, false); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%+v: %v", tc, err)
		}
	}
}

func TestCatalogRequiresOptionsAndListedDefault(t *testing.T) {
	for _, p := range []ai.ModelProfile{{Provider: "codex-cli", Runtime: "cli"}, {Provider: "openai", Runtime: "api"}} {
		entry := catalogEntry{Provider: p.Provider, Runtime: p.Runtime, Model: "missing"}
		if err := entry.apply(&p); err == nil {
			t.Fatalf("%s: accepted an empty catalog", p.Runtime)
		}
		entry.ModelOptions = []ai.ModelOption{{ID: "other"}}
		if err := entry.apply(&p); err == nil {
			t.Fatalf("%s: accepted an unlisted default", p.Runtime)
		}
	}
}

func shippedProfiles(t *testing.T, path string) []ai.ModelProfile {
	t.Helper()
	raw, err := decode(path)
	if err != nil {
		t.Fatal(err)
	}
	models, err := parseModels(raw, false)
	if err != nil {
		t.Fatal(err)
	}
	return models.Profiles
}

// A rollback restores images alone, so the cluster manifests keep the variables that older
// images read their default API model from. Remove this with modelEnvironmentVariable.
func TestClusterKeepsModelVariablesForRollbackTargets(t *testing.T) {
	for _, workload := range []string{"api", "agent"} {
		manifest, err := os.ReadFile(filepath.Join("..", "..", "..", "infra", "deploy", "base", "application", workload+"-deployment.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range shippedProfiles(t, baseConfigMapFile(t)) {
			variable := p.LegacyModelEnvironmentVariable
			if p.Runtime == "api" && (variable == "" || !strings.Contains(string(manifest), "name: "+variable)) {
				t.Errorf("%s: a rollback target would have no default model for %q", workload, p.ID)
			}
		}
	}
}

// The cluster's API validates a selection that a local process or the CLI worker runs, so
// each shipped configuration must give a profile the same catalog entry.
func TestShippedConfigurationsShareCatalogEntries(t *testing.T) {
	cluster := shippedProfiles(t, baseConfigMapFile(t))
	local := shippedProfiles(t, filepath.Join("..", "..", "config.yaml"))
	vm := shippedProfiles(t, filepath.Join("..", "..", "..", "infra", "deploy", "agent-vm", "config.yaml"))
	if len(local) != len(cluster) {
		t.Errorf("%d local profiles, %d in the cluster", len(local), len(cluster))
	}
	for _, p := range slices.Concat(local, vm) {
		i := slices.IndexFunc(cluster, func(other ai.ModelProfile) bool { return other.ID == p.ID })
		if i < 0 || p.CatalogProfile == "" || p.CatalogProfile != cluster[i].CatalogProfile {
			t.Errorf("profile %q does not share the cluster's catalog entry", p.ID)
		}
	}
}
