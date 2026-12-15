package config

import (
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
		{ID: "custom-api", Provider: "openai", Runtime: "api", CatalogProfile: "openai-api", ModelEnvironmentVariable: "MY_MODEL"},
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
	if api.Model != "" || api.ModelEnvironmentVariable != "MY_MODEL" || len(api.ModelOptions) == 0 {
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

func TestCatalogRequiresOptionsAndListedCLIDefault(t *testing.T) {
	p := ai.ModelProfile{Provider: "codex-cli", Runtime: "cli"}
	entry := catalogEntry{Provider: p.Provider, Runtime: p.Runtime, Model: "missing"}
	if err := entry.apply(&p); err == nil {
		t.Fatal("accepted an empty catalog")
	}
	entry.ModelOptions = []ai.ModelOption{{ID: "other"}}
	if err := entry.apply(&p); err == nil {
		t.Fatal("accepted an unlisted default")
	}
}

func TestWorkerTemplateResolvesTheSameCatalogAsTheAPI(t *testing.T) {
	raw, err := decode(filepath.Join("..", "..", "..", "infra", "deploy", "agent-vm", "config.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	vm, err := parseModels(raw, false)
	if err != nil {
		t.Fatal(err)
	}
	raw, err = decode(baseConfigMapFile(t))
	if err != nil {
		t.Fatal(err)
	}
	api, err := parseModels(raw, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range vm.Profiles {
		i := slices.IndexFunc(api.Profiles, func(other ai.ModelProfile) bool { return other.ID == p.ID })
		if i < 0 || p.CatalogProfile == "" || p.CatalogProfile != api.Profiles[i].CatalogProfile || p.Model != api.Profiles[i].Model {
			t.Errorf("profile %q has inconsistent VM and API choices", p.ID)
		}
	}
}
