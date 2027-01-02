// Splits a message into the parts that an adapter with explicit prompt caching marks.

package providers

import "github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents"

// splitAtCacheBoundaries returns the texts that end at the message's cache boundaries and
// the rest of the message, which only this request sends. Boundaries out of order or out
// of range are ignored.
func splitAtCacheBoundaries(message agents.Message) (stable []string, rest string) {
	start := 0
	for _, end := range message.CacheBoundaries {
		if end <= start || end >= len(message.Content) {
			continue
		}
		stable = append(stable, message.Content[start:end])
		start = end
	}
	return stable, message.Content[start:]
}
