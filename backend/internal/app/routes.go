package app

import "github.com/twhAuto/autonomous_battlefield/backend/internal/platform/identity/authn"

// apiRoutes is the complete public API access policy, the platform's own routes
// included. authn.Policy denies a /v1 request that matches no entry, whatever handler is
// registered. A wildcard also matches more specific paths: without its own entry,
// /v1/battles/allowance would get the permission of /v1/battles/{id}. The OpenAPI contract
// test checks the published specification against this table.
var apiRoutes = []authn.Route{
	{Pattern: "GET /v1/auth/session", Public: true, CI: true},
	{Pattern: "POST /v1/auth/login", Public: true},
	{Pattern: "POST /v1/auth/logout"},
	{Pattern: "PUT /v1/profile", Permission: authn.PermissionPlay},

	{Pattern: "GET /v1/factions", Permission: authn.PermissionView},
	{Pattern: "GET /v1/faction-rulesets", Permission: authn.PermissionView},
	{Pattern: "POST /v1/factions", Permission: authn.PermissionPlay},
	{Pattern: "PUT /v1/factions/{id}", Permission: authn.PermissionPlay},
	{Pattern: "DELETE /v1/factions/{id}", Permission: authn.PermissionPlay},
	{Pattern: "GET /v1/scenarios", Permission: authn.PermissionView, CI: true},
	{Pattern: "GET /v1/model-profiles", Permission: authn.PermissionPlay},
	{Pattern: "POST /v1/battles", Permission: authn.PermissionPlay},
	{Pattern: "GET /v1/battles/allowance", Permission: authn.PermissionPlay},
	{Pattern: "GET /v1/battles", Permission: authn.PermissionView},
	{Pattern: "GET /v1/battles/rules-versions", Permission: authn.PermissionView},
	{Pattern: "GET /v1/battles/{id}", Permission: authn.PermissionView},
	{Pattern: "POST /v1/battles/{id}/stop", Permission: authn.PermissionPlay},
	{Pattern: "POST /v1/battles/{id}/pause", Permission: authn.PermissionPlay},
	{Pattern: "POST /v1/battles/{id}/resume", Permission: authn.PermissionPlay},
	{Pattern: "GET /v1/battles/{id}/factions/{factionId}/view", Permission: authn.PermissionView},
	{Pattern: "GET /v1/battles/{id}/events", Permission: authn.PermissionView},
	{Pattern: "GET /v1/battles/{id}/spectator", Permission: authn.PermissionView},
	{Pattern: "GET /v1/battles/{id}/replay", Permission: authn.PermissionView},
	{Pattern: "GET /v1/battles/{id}/decisions", Permission: authn.PermissionView},
	{Pattern: "GET /v1/faction-background-generations/options", Permission: authn.PermissionPlay},
	{Pattern: "POST /v1/faction-background-generations", Permission: authn.PermissionPlay},
	{Pattern: "GET /v1/faction-background-generations/{id}", Permission: authn.PermissionPlay},

	{Pattern: "GET /v1/battles/{id}/decisions/{requestId}/context", Permission: authn.PermissionInspect},

	{Pattern: "GET /v1/leagues", Permission: authn.PermissionView},
	{Pattern: "GET /v1/leagues/{id}", Permission: authn.PermissionView},
	{Pattern: "GET /v1/analytics", Permission: authn.PermissionView},
	{Pattern: "GET /v1/analytics/elo", Permission: authn.PermissionView},
	{Pattern: "POST /v1/leagues", Permission: authn.PermissionAdmin},
	{Pattern: "POST /v1/leagues/{id}/cancel", Permission: authn.PermissionAdmin},
	{Pattern: "POST /v1/leagues/{id}/entrants/{entrant}/disqualify", Permission: authn.PermissionAdmin},

	{Pattern: "GET /v1/admin/model-access", Permission: authn.PermissionAdmin},
	{Pattern: "PUT /v1/admin/model-access", Permission: authn.PermissionAdmin},
	{Pattern: "GET /v1/admin/members", Permission: authn.PermissionAdmin},
	{Pattern: "POST /v1/admin/members", Permission: authn.PermissionAdmin},
	{Pattern: "DELETE /v1/admin/members/{id}", Permission: authn.PermissionAdmin},
	{Pattern: "POST /v1/admin/members/retry", Permission: authn.PermissionAdmin},
}

// PublicAPIRoutes lists every "METHOD /path" pattern the public API serves.
func PublicAPIRoutes() []string {
	patterns := make([]string, 0, len(apiRoutes))
	for _, route := range apiRoutes {
		patterns = append(patterns, route.Pattern)
	}
	return patterns
}
