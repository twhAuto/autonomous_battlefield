package authn

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// testPolicy has a route of every kind, so the checks here need no application's table.
func testPolicy() *Policy {
	return NewPolicy([]Route{
		{Pattern: "GET /v1/auth/session", Public: true, CI: true},
		{Pattern: "POST /v1/auth/login", Public: true},
		{Pattern: "POST /v1/auth/logout"},
		{Pattern: "GET /v1/catalog", Permission: PermissionView, CI: true},
		{Pattern: "GET /v1/items", Permission: PermissionView},
		{Pattern: "GET /v1/items/{id}/history", Permission: PermissionView},
		{Pattern: "POST /v1/items", Permission: PermissionPlay},
		{Pattern: "GET /v1/items/allowance", Permission: PermissionPlay},
		{Pattern: "POST /v1/items/{id}/stop", Permission: PermissionPlay},
		{Pattern: "GET /v1/choices", Permission: PermissionPlay},
		{Pattern: "GET /v1/items/{id}/history/{entry}/details", Permission: PermissionInspect},
		{Pattern: "GET /v1/admin/settings", Permission: PermissionAdmin},
		{Pattern: "PUT /v1/admin/settings", Permission: PermissionAdmin},
	})
}

// A careless edit to an application's table must stop the process, not widen access.
func TestNewPolicyRefusesTablesThatCouldWidenAccess(t *testing.T) {
	for _, tt := range []struct {
		name, message string
		routes        []Route
	}{
		{"no method", "METHOD /v1/", []Route{{Pattern: "/v1/items", Permission: PermissionView}}},
		{"empty method", "METHOD /v1/", []Route{{Pattern: " /v1/items", Permission: PermissionView}}},
		{"outside the API", "METHOD /v1/", []Route{{Pattern: "GET /items", Permission: PermissionView}}},
		{"forgotten permission", "omit a permission", []Route{{Pattern: "GET /v1/items"}}},
		{"public without being an identity route", "omit a permission", []Route{{Pattern: "GET /v1/items", Public: true}}},
		{"public with a permission", "public route", []Route{{Pattern: "GET /v1/items", Permission: PermissionView, Public: true}}},
		{"CI wildcard", "literal path", []Route{{Pattern: "GET /v1/items/{id}", Permission: PermissionView, CI: true}}},
		{"listed twice", "listed twice", []Route{{Pattern: "GET /v1/items", Permission: PermissionAdmin}, {Pattern: "GET /v1/items", Permission: PermissionView}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			defer func() {
				if message, _ := recover().(string); !strings.Contains(message, tt.message) {
					t.Fatalf("panic = %q, want it to mention %q", message, tt.message)
				}
			}()
			NewPolicy(tt.routes)
		})
	}
}

func TestPolicyWithoutRoutesAdmitsNothing(t *testing.T) {
	policy := NewPolicy(nil)
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	for _, path := range []string{"/v1/auth/login", "/v1/auth/session", "/v1/items"} {
		anonymous := httptest.NewRecorder()
		policy.RequireAuthentication(true, rejectingAuthenticator{}, next).ServeHTTP(anonymous, httptest.NewRequest(http.MethodGet, path, nil))
		if anonymous.Code != http.StatusUnauthorized {
			t.Errorf("%s without an identity = %d, want 401", path, anonymous.Code)
		}
		request := httptest.NewRequest(http.MethodGet, path, nil)
		admin := httptest.NewRecorder()
		policy.Authorize(next).ServeHTTP(admin, request.WithContext(WithActor(request.Context(), Actor{ID: "owner", Role: Admin})))
		if admin.Code != http.StatusForbidden {
			t.Errorf("%s as an administrator = %d, want 403", path, admin.Code)
		}
	}
}

func TestPolicyKeepsItsOwnCopyOfTheTable(t *testing.T) {
	routes := []Route{{Pattern: "GET /v1/items", Permission: PermissionAdmin}}
	policy := NewPolicy(routes)
	routes[0].Permission = PermissionView
	request := httptest.NewRequest(http.MethodGet, "/v1/items", nil)
	response := httptest.NewRecorder()
	policy.Authorize(http.NotFoundHandler()).ServeHTTP(response, request.WithContext(WithActor(request.Context(), Actor{ID: "guest", Role: Guest})))
	if response.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want the permission the policy was built with", response.Code)
	}
}
