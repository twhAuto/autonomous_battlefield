package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunPrintsTheRenderedSettings(t *testing.T) {
	directory := t.TempDir()
	defaults, changes := filepath.Join(directory, "default.yaml"), filepath.Join(directory, "changes.yaml")
	for path, content := range map[string]string{defaults: "a: 1\nb: 2\n", changes: "b: 3\n"} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var output bytes.Buffer
	if err := run([]string{defaults, changes}, &output); err != nil {
		t.Fatal(err)
	}
	if want := "a: 1\nb: 3\n"; output.String() != want {
		t.Errorf("printed %q, want %q", output.String(), want)
	}

	missing := filepath.Join(directory, "missing.yaml")
	for want, paths := range map[string][]string{
		"usage":                   {defaults},
		"missing.yaml":            {missing, changes},
		"no such file":            {defaults, missing},
		"default.yaml: a: repeat": {defaults, defaults},
	} {
		output.Reset()
		if err := run(paths, &output); err == nil || !strings.Contains(err.Error(), want) || output.Len() != 0 {
			t.Errorf("%v: error %v with output %q, want %q", paths, err, output.String(), want)
		}
	}
}
