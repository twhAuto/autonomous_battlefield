package config

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

type listedSetting struct {
	Name         string
	Group        string
	Secret       bool
	RequiredWhen string
}

var environmentName = regexp.MustCompile(`^[A-Z][A-Z0-9]*(_[A-Z0-9]+)+$`)

// Deployment tooling validates and splits environment files by this list alone, so a
// variable missing from it would be rejected as unknown.
func TestSettingsListNamesEveryVariableTheBackendReads(t *testing.T) {
	listed := listedSettings(t)
	for _, directory := range []string{".", filepath.Join("..", "observability")} {
		for name, path := range environmentNamesIn(t, directory) {
			if _, ok := listed[name]; !ok {
				t.Errorf("%s reads %s, which backend/settings/environment.json does not list", path, name)
			}
		}
	}
	for _, profile := range shippedProfiles(t, renderedSettings(t, "cluster")) {
		for _, name := range []string{profile.CredentialEnvironmentVariable, profile.AvailabilityEnvironmentVariable, profile.LegacyModelEnvironmentVariable} {
			if _, ok := listed[name]; name != "" && !ok {
				t.Errorf("profile %s uses %s, which backend/settings/environment.json does not list", profile.ID, name)
			}
		}
	}
}

func TestSettingsListMarksSecretsAndResolvesReferences(t *testing.T) {
	listed := listedSettings(t)
	secret := regexp.MustCompile(`(PASSWORD|SECRET|TOKEN|API_KEY|DATABASE_URL)$`)
	for name, setting := range listed {
		if setting.Secret != secret.MatchString(name) {
			t.Errorf("%s: secret = %t does not match its name", name, setting.Secret)
		}
		if _, ok := listed[setting.RequiredWhen]; setting.RequiredWhen != "" && !ok {
			t.Errorf("%s depends on %s, which is not listed", name, setting.RequiredWhen)
		}
	}
}

func listedSettings(t *testing.T) map[string]listedSetting {
	t.Helper()
	source, err := os.ReadFile(filepath.Join("..", "..", "settings", "environment.json"))
	if err != nil {
		t.Fatal(err)
	}
	var list struct{ Settings, Workload []listedSetting }
	if err := json.Unmarshal(source, &list); err != nil {
		t.Fatal(err)
	}
	listed := map[string]listedSetting{}
	for _, setting := range append(list.Settings, list.Workload...) {
		if _, duplicate := listed[setting.Name]; duplicate || !environmentName.MatchString(setting.Name) {
			t.Errorf("invalid or duplicate setting %q", setting.Name)
		}
		listed[setting.Name] = setting
	}
	for _, setting := range list.Settings {
		if setting.Group == "" {
			t.Errorf("%s has no group", setting.Name)
		}
	}
	return listed
}

// environmentNamesIn maps each string literal shaped like an environment variable to the
// file that holds it.
func environmentNamesIn(t *testing.T, directory string) map[string]string {
	t.Helper()
	names := map[string]string{}
	err := filepath.WalkDir(directory, func(path string, _ fs.DirEntry, err error) error {
		if err != nil || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		return addEnvironmentNames(names, path)
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(names) == 0 {
		t.Fatalf("no environment variables found in %s", directory)
	}
	return names
}

func addEnvironmentNames(names map[string]string, path string) error {
	file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
	if err != nil {
		return err
	}
	ast.Inspect(file, func(node ast.Node) bool {
		if literal, ok := node.(*ast.BasicLit); ok && literal.Kind == token.STRING {
			if value, err := strconv.Unquote(literal.Value); err == nil && environmentName.MatchString(value) {
				names[value] = path
			}
		}
		return true
	})
	return nil
}
