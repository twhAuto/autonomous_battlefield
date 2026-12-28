// Defines the operator's model profiles and the models each one offers.

package agents

import (
	"os"
	"strings"
)

// ModelOption is an operator-approved model and its provider-supported efforts.
// Aliases are other identifiers that select the option, such as a CLI model alias it
// replaced, so selections and access rules saved with one keep resolving to ID.
type ModelOption struct {
	ID                     string   `json:"id" yaml:"id"`
	Aliases                []string `json:"aliases,omitempty" yaml:"aliases"`
	ReasoningEfforts       []string `json:"reasoningEfforts,omitempty" yaml:"reasoningEfforts"`
	DefaultReasoningEffort string   `json:"defaultReasoningEffort,omitempty" yaml:"defaultReasoningEffort"`
}

type ModelProfile struct {
	CatalogProfile                  string        `json:"-" yaml:"catalogProfile,omitempty"`
	PrefetchContext                 *bool         `json:"-" yaml:"prefetchContext,omitempty"`
	ModelOptions                    []ModelOption `json:"modelOptions,omitempty" yaml:"modelOptions"`
	ReasoningEffort                 string        `json:"-" yaml:"-"`
	AllowedRoles                    []string      `json:"-" yaml:"allowedRoles"`
	ID                              string        `json:"id" yaml:"id"`
	DisplayName                     string        `json:"displayName" yaml:"displayName"`
	Provider                        string        `json:"provider" yaml:"provider"`
	Runtime                         string        `json:"runtime" yaml:"runtime"`
	Model                           string        `json:"-" yaml:"model,omitempty"`
	CredentialEnvironmentVariable   string        `json:"-" yaml:"credentialEnvironmentVariable"`
	AvailabilityEnvironmentVariable string        `json:"-" yaml:"availabilityEnvironmentVariable"`
	SupportedVersionPrefix          string        `json:"-" yaml:"supportedVersionPrefix"`
	Scope                           string        `json:"scope" yaml:"scope"`
	MaxOutputTokens                 int           `json:"-" yaml:"maxOutputTokens"`
	MaxSteps                        int           `json:"-" yaml:"maxSteps"`
	Enabled                         bool          `json:"-" yaml:"enabled"`
	ModelLabel                      string        `json:"modelLabel" yaml:"-"`
	Available                       bool          `json:"available" yaml:"-"`
	ToolCapability                  bool          `json:"toolCapability" yaml:"-"`
	UnavailableReason               string        `json:"unavailableReason,omitempty" yaml:"-"`

	// ModelRoles holds the model access policy's roles for individual model options. A
	// model without an entry allows every role the profile allows.
	ModelRoles map[string][]string `json:"-" yaml:"-"`
}

// PrefetchesContext reports whether a session may receive its job's context inline.
// Prefetch is the default; only an explicit prefetchContext: false opts out.
func (p ModelProfile) PrefetchesContext() bool {
	return p.PrefetchContext == nil || *p.PrefetchContext
}

// AvailabilityFlagSet reports whether the profile's availability variable is "true",
// ignoring case and surrounding space. Configuration and the profile catalog both
// decide availability through it.
func (p ModelProfile) AvailabilityFlagSet() bool {
	return strings.EqualFold(strings.TrimSpace(os.Getenv(p.AvailabilityEnvironmentVariable)), "true")
}
