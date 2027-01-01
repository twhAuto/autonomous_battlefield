// Parses and validates the AI sections: the model catalog, the agent and the gateway.
package config

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents"
)

// Models is the model-profile catalog the API server lists and the agent runs.
type Models struct {
	// Environment is local or cluster.
	Environment string
	Profiles    []agents.ModelProfile
}

type Agent struct {
	Concurrency   int
	HealthAddress string
	MCPURL        string
	// Secret is the one of the place where this agent runs.
	Secret string
}

type Gateway struct {
	Address          string
	AllowedOrigins   []string
	CapabilitySecret string
	// The secrets that the agents in the cluster and the agent with the CLIs may use: the
	// present one and, while it is being replaced, the one before.
	APIAgentSecrets, CLIAgentSecrets []string
}

func parseModels(raw fileConfig, production bool) (Models, error) {
	environment, err := parseAIEnvironment(raw.AI.Environment)
	if err != nil {
		return Models{}, err
	}
	profiles, err := resolveCatalogProfiles(raw.AI.Profiles)
	if err != nil {
		return Models{}, err
	}
	if err := validateAIProfiles(profiles, production); err != nil {
		return Models{}, err
	}
	return Models{Environment: environment, Profiles: profiles}, nil
}

func parseDecisionTimeout(raw fileConfig) (time.Duration, error) {
	return parseOptionalDuration("ai.decisionTimeout", raw.AI.DecisionTimeout, 3*time.Minute)
}

func parseAgent(raw fileConfig) (Agent, error) {
	concurrency := 1
	if raw.AI.AgentConcurrency != nil {
		concurrency = *raw.AI.AgentConcurrency
	}
	if concurrency < 1 || concurrency > 8 {
		return Agent{}, fmt.Errorf("ai.agentConcurrency must be between 1 and 8")
	}
	secret := os.Getenv(envAgentSecret)
	if err := requireAgentSecret(envAgentSecret, secret); err != nil {
		return Agent{}, err
	}
	return Agent{
		Concurrency:   concurrency,
		HealthAddress: stringOrDefault(raw.AI.AgentHealthAddress, ":8083"),
		MCPURL:        stringOrDefault(raw.AI.MCPURL, "http://127.0.0.1:8084/mcp"),
		Secret:        secret,
	}, nil
}

func parseGateway(raw fileConfig) (Gateway, error) {
	capabilitySecret := strings.TrimSpace(os.Getenv(envCapabilitySecret))
	if err := requireSecret(envCapabilitySecret, capabilitySecret, minimumSecretBytes); err != nil {
		return Gateway{}, err
	}
	// Two holders of one secret could not be told apart.
	holders := map[string]string{capabilitySecret: envCapabilitySecret}
	apiSecrets, err := agentSecrets(holders, envAgentSecret, envPreviousAgentSecret)
	if err == nil && len(apiSecrets) == 0 {
		err = requireAgentSecret(envAgentSecret, "")
	}
	if err != nil {
		return Gateway{}, err
	}
	cliSecrets, err := agentSecrets(holders, envCLIAgentSecret, envPreviousCLISecret)
	if err != nil {
		return Gateway{}, err
	}
	return Gateway{
		Address:          stringOrDefault(raw.AI.AIGatewayAddress, ":8084"),
		AllowedOrigins:   append([]string(nil), raw.AI.AllowedOrigins...),
		CapabilitySecret: capabilitySecret,
		APIAgentSecrets:  apiSecrets,
		CLIAgentSecrets:  cliSecrets,
	}, nil
}

// requireAgentSecret also refuses spaces at the ends, which an HTTP header does not keep.
func requireAgentSecret(name, value string) error {
	if strings.TrimSpace(value) != value {
		return fmt.Errorf("environment variable %q must not begin or end with a space", name)
	}
	return requireSecret(name, value, minimumSecretBytes)
}

// agentSecrets reads the secret of an agent and, while it is being replaced, the one before.
// It returns none if neither is set, and refuses a secret that another variable holds too.
func agentSecrets(holders map[string]string, current, previous string) ([]string, error) {
	names := []string{current, previous}
	if os.Getenv(previous) == "" {
		names = names[:1]
		if os.Getenv(current) == "" {
			return nil, nil
		}
	}
	var secrets []string
	for _, name := range names {
		secret := os.Getenv(name)
		if err := requireAgentSecret(name, secret); err != nil {
			return nil, err
		}
		if holder, taken := holders[secret]; taken {
			return nil, fmt.Errorf("environment variables %q and %q must hold different secrets", name, holder)
		}
		holders[secret] = name
		secrets = append(secrets, secret)
	}
	return secrets, nil
}

func parseAIEnvironment(value string) (string, error) {
	environment := stringOrDefault(value, "local")
	if environment != "local" && environment != "cluster" {
		return "", fmt.Errorf("ai.environment must be local or cluster")
	}
	return environment, nil
}

func validateAIProfiles(profiles []agents.ModelProfile, production bool) error {
	seen := make(map[string]bool, len(profiles))
	for _, profile := range profiles {
		id := strings.TrimSpace(profile.ID)
		if id == "" || seen[id] {
			return fmt.Errorf("ai profile IDs must be unique and non-empty")
		}
		seen[id] = true
		if err := validateAIProfile(profile, production); err != nil {
			return err
		}
	}
	return nil
}

func validateProfileRoles(profile agents.ModelProfile) error {
	seen := map[string]bool{}
	for _, role := range profile.AllowedRoles {
		if seen[role] || (role != "player" && role != "tester" && role != "admin") {
			return fmt.Errorf("invalid allowedRoles for profile %q", profile.ID)
		}
		seen[role] = true
	}
	return nil
}

func validateAIProfile(profile agents.ModelProfile, production bool) error {
	if err := agents.ValidateModelOptions(profile); err != nil {
		return err
	}
	if err := validateProfileRoles(profile); err != nil {
		return err
	}
	if production && cliProfileMayRun(profile) && os.Getenv(envCLIIsolationVerified) != "true" {
		return fmt.Errorf("CLI profiles require verified VM isolation in production")
	}

	if profile.MaxSteps < 1 || profile.MaxSteps > 10 {
		return fmt.Errorf("ai profile %q maxSteps must be between 1 and 10", profile.ID)
	}
	switch profile.Runtime {
	case "api":
		return validateAPIProfileLimits(profile)
	case "cli":
		return validateCLIProfilePins(profile)
	}
	return nil
}

func validateAPIProfileLimits(profile agents.ModelProfile) error {
	if profile.MaxOutputTokens < 1 {
		return fmt.Errorf("ai profile %q maxOutputTokens must be positive", profile.ID)
	}
	if !listsModel(profile.ModelOptions, profile.Model) {
		return fmt.Errorf("ai profile %q model must be one of its modelOptions", profile.ID)
	}
	return nil
}

func validateCLIProfilePins(profile agents.ModelProfile) error {
	if strings.TrimSpace(profile.SupportedVersionPrefix) == "" {
		return fmt.Errorf("ai profile %q supportedVersionPrefix is required", profile.ID)
	}
	if strings.TrimSpace(profile.Model) == "" {
		return fmt.Errorf("ai profile %q model is required", profile.ID)
	}
	return nil
}

// cliProfileMayRun reports whether an enabled CLI profile could be offered. A profile
// without an availability variable is always offered; otherwise the variable decides,
// read exactly as the profile catalog reads it.
func cliProfileMayRun(profile agents.ModelProfile) bool {
	if !profile.Enabled || profile.Runtime != "cli" {
		return false
	}
	return profile.AvailabilityEnvironmentVariable == "" || profile.AvailabilityFlagSet()
}
