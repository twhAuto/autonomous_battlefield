// Turns stable operational event names into readable log messages using structured
// fields supplied by callers.

package logging

import (
	"fmt"
	"log/slog"
	"strings"
)

// Messages is how an application's events read in a log line. An event without a title
// reads as its own name. The message repeats only the listed fields, in this order, so
// an attribute nobody listed never reaches it.
type Messages struct {
	Titles map[string]string // by event name
	Fields []Field
}

// Field names an attribute that messages repeat and the label it gets there.
type Field struct{ Key, Label string }

func (m Messages) readable(event string, fields map[string]slog.Value) string {
	title := m.Titles[event]
	if title == "" {
		title = strings.ReplaceAll(event, "_", " ")
		title = strings.ToUpper(title[:1]) + title[1:]
	}
	parts := []string{title}
	for _, field := range m.Fields {
		value, ok := fields[field.Key]
		if !ok || value.Any() == nil || value.String() == "" {
			continue
		}
		parts = append(parts, field.Label+": "+fmt.Sprint(value.Any()))
	}
	message := strings.Join(parts, "; ")
	if service, ok := fields["service"]; ok {
		message = "[" + service.String() + "] " + message
	}
	return message
}
