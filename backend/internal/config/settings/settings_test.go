package settings

import (
	"strings"
	"testing"
)

const defaults = `
# File comment.

http:
  address: "127.0.0.1:8080"
  timeout: 5s
cache:
  ttl: 1h
ai:
  origins:
    - http://localhost
  profiles:
    - id: first
      # Explains the limit.
      limit: 10
      enabled: true
    - id: second
      enabled: true
`

func TestRenderAppliesOnlyTheChanges(t *testing.T) {
	changes := `
# What this environment changes.

http:
  address: ":8080"
cache: null
ai:
  origins: []
  # Added for this environment.
  extra: value
  profiles:
    first:
      enabled: false
      label: "2.1 "
    second: null
`
	want := `http:
  address: ":8080"
  timeout: 5s
ai:
  origins: []
  profiles:
    - id: first
      # Explains the limit.
      limit: 10
      enabled: false
      label: "2.1 "
  # Added for this environment.
  extra: value
`
	got, err := Render([]byte(defaults), []byte(changes))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("rendered:\n%s\nwant:\n%s", got, want)
	}
}

func TestRenderUsesTheCommentOnAChangedKey(t *testing.T) {
	got, err := Render([]byte("a:\n  # Default reason.\n  b: 1\n"), []byte("a:\n  # Changed reason.\n  b: 2\n"))
	if err != nil {
		t.Fatal(err)
	}
	if want := "a:\n  # Changed reason.\n  b: 2\n"; string(got) != want {
		t.Errorf("rendered %q, want %q", got, want)
	}
}

func TestRenderRejectsChangesThatDoNothing(t *testing.T) {
	for changes, want := range map[string]string{
		"http: {timeout: \"5s\"}":                    "http.timeout: repeats the default",
		"ai: {origins: [http://localhost]}":          "ai.origins: repeats the default",
		"ai: {profiles: {first: {limit: 10}}}":       "ai.profiles.first.limit: repeats the default",
		"http: {missing: null}":                      "http.missing: cannot remove",
		"ai: {profiles: {third: {enabled: false}}}":  "ai.profiles.third: the defaults have no item",
		"ai: {profiles: {first: off}}":               "ai.profiles.first: must be a mapping",
		"ai: {origins: {http://localhost: changed}}": "the defaults have no item",
	} {
		if _, err := Render([]byte(defaults), []byte(changes)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: error %v, want %q", changes, err, want)
		}
	}
}

func TestRenderRejectsFilesThatAreNotOneMapping(t *testing.T) {
	for _, source := range []string{"", "- a", "a: [", "text"} {
		if _, err := Render([]byte(source), []byte("a: 1")); err == nil || !strings.Contains(err.Error(), "default settings") {
			t.Errorf("defaults %q: %v", source, err)
		}
		if _, err := Render([]byte("a: 1"), []byte(source)); err == nil || !strings.Contains(err.Error(), "changed settings") {
			t.Errorf("changes %q: %v", source, err)
		}
	}
}
