// The settings command prints one environment's settings: the default file with that
// environment's changes applied. scripts/dev/render-settings.sh writes the deployed copies.
package main

import (
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/config/settings"
)

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "settings:", err)
		os.Exit(1)
	}
}

func run(paths []string, output io.Writer) error {
	if len(paths) != 2 {
		return errors.New("usage: settings DEFAULT_FILE CHANGES_FILE")
	}
	defaults, err := os.ReadFile(paths[0])
	if err != nil {
		return err
	}
	changes, err := os.ReadFile(paths[1])
	if err != nil {
		return err
	}
	rendered, err := settings.Render(defaults, changes)
	if err != nil {
		return fmt.Errorf("%s: %w", paths[1], err)
	}
	_, err = output.Write(rendered)
	return err
}
