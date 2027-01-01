// Defines provider failure categories shared by HTTP adapters and the runner's fallback
// classification.

package providers

import "errors"

var (
	ErrRefusal   = errors.New("model refused the decision request")
	ErrRateLimit = errors.New("model provider rate limit")
	// ErrOutputLimit reports a turn that the output limit cut off. Its tool calls may be
	// incomplete, so none of them runs.
	ErrOutputLimit = errors.New("model used up its output token limit")
)
