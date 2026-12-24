// Package settings builds the settings of one environment from the default settings file
// and a short file that holds only what the environment changes.
package settings

import (
	"bytes"
	"errors"
	"fmt"

	"go.yaml.in/yaml/v3"
)

const nullTag = "!!null"

// Render applies changes to the default settings. A mapping changes the keys it names, a
// null removes a key, and any other value replaces the default. A list whose items have an
// id is changed through a mapping from those ids.
//
// Changes must differ from the defaults. Repeating a default value or removing a key that
// does not exist is an error, so the file cannot keep entries that no longer matter.
func Render(defaults, changes []byte) ([]byte, error) {
	base, err := mapping(defaults)
	if err != nil {
		return nil, fmt.Errorf("default settings: %w", err)
	}
	overlay, err := mapping(changes)
	if err != nil {
		return nil, fmt.Errorf("changed settings: %w", err)
	}
	if err := mergeMapping("", base, overlay); err != nil {
		return nil, err
	}
	var output bytes.Buffer
	encoder := yaml.NewEncoder(&output)
	encoder.SetIndent(2)
	if err := encoder.Encode(base); err != nil {
		return nil, err
	}
	if err := encoder.Close(); err != nil {
		return nil, err
	}
	return output.Bytes(), nil
}

func mapping(source []byte) (*yaml.Node, error) {
	var document yaml.Node
	if err := yaml.Unmarshal(source, &document); err != nil {
		return nil, err
	}
	if len(document.Content) != 1 || document.Content[0].Kind != yaml.MappingNode {
		return nil, errors.New("must be one YAML mapping")
	}
	return document.Content[0], nil
}

// mergeMapping changes base in place. A mapping node holds its keys and values as
// alternating children.
func mergeMapping(path string, base, overlay *yaml.Node) error {
	for i := 0; i < len(overlay.Content); i += 2 {
		key, value := overlay.Content[i], overlay.Content[i+1]
		at := path + key.Value
		found := keyIndex(base, key.Value)
		switch {
		case found < 0 && value.Tag == nullTag:
			return fmt.Errorf("%s: cannot remove a key that the defaults do not have", at)
		case found < 0:
			base.Content = append(base.Content, key, value)
		case value.Tag == nullTag:
			base.Content = append(base.Content[:found], base.Content[found+2:]...)
		default:
			if key.HeadComment != "" {
				base.Content[found].HeadComment = key.HeadComment
			}
			merged, err := mergeValue(at, base.Content[found+1], value)
			if err != nil {
				return err
			}
			base.Content[found+1] = merged
		}
	}
	return nil
}

func mergeValue(path string, base, overlay *yaml.Node) (*yaml.Node, error) {
	switch {
	case overlay.Kind == yaml.MappingNode && base.Kind == yaml.MappingNode:
		return base, mergeMapping(path+".", base, overlay)
	case overlay.Kind == yaml.MappingNode && base.Kind == yaml.SequenceNode:
		return base, mergeItems(path+".", base, overlay)
	case equal(base, overlay):
		return nil, fmt.Errorf("%s: repeats the default value; remove it", path)
	}
	return overlay, nil
}

func mergeItems(path string, base, overlay *yaml.Node) error {
	for i := 0; i < len(overlay.Content); i += 2 {
		id, value := overlay.Content[i].Value, overlay.Content[i+1]
		found := itemIndex(base, id)
		if found < 0 {
			return fmt.Errorf("%s%s: the defaults have no item with this id", path, id)
		}
		if value.Tag == nullTag {
			base.Content = append(base.Content[:found], base.Content[found+1:]...)
			continue
		}
		if value.Kind != yaml.MappingNode {
			return fmt.Errorf("%s%s: must be a mapping, or null to remove the item", path, id)
		}
		if err := mergeMapping(path+id+".", base.Content[found], value); err != nil {
			return err
		}
	}
	return nil
}

func keyIndex(node *yaml.Node, key string) int {
	for i := 0; i < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			return i
		}
	}
	return -1
}

func itemIndex(list *yaml.Node, id string) int {
	for i, item := range list.Content {
		if item.Kind != yaml.MappingNode {
			continue
		}
		if at := keyIndex(item, "id"); at >= 0 && item.Content[at+1].Value == id {
			return i
		}
	}
	return -1
}

// equal compares values and ignores quoting, style and comments.
func equal(a, b *yaml.Node) bool {
	if a.Kind != b.Kind || a.Tag != b.Tag || a.Value != b.Value || len(a.Content) != len(b.Content) {
		return false
	}
	for i := range a.Content {
		if !equal(a.Content[i], b.Content[i]) {
			return false
		}
	}
	return true
}
