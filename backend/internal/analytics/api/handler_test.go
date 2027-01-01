// Checks the analytics route's query parsing, response and error statuses.

package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/analytics"
	analyticsservice "github.com/twhAuto/autonomous_battlefield/backend/internal/analytics/service"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/game"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/apierror"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/identity/authn"
	"github.com/twhAuto/autonomous_battlefield/backend/test/apicontract/openapitest"
)

type fakeRepo struct {
	results []analytics.EloResult
	filter  analyticsservice.Filter
	err     error
}

func (r *fakeRepo) WalkElo(_ context.Context, filter analyticsservice.Filter, _ string, visit func(analytics.EloResult)) error {
	r.filter = filter
	for _, result := range r.results {
		visit(result)
	}
	return r.err
}

func (r *fakeRepo) CompletedBattles(_ context.Context, filter analyticsservice.Filter, _ int) ([]analytics.Battle, error) {
	r.filter = filter
	return nil, r.err
}

func serve(t *testing.T, repo *fakeRepo, role authn.Role, target string) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	NewHandler(analyticsservice.New(repo, "9")).RegisterRoutes(mux)
	request := httptest.NewRequest(http.MethodGet, target, nil)
	request = request.WithContext(authn.WithActor(request.Context(), authn.Actor{ID: "actor", Role: role}))
	response := httptest.NewRecorder()
	openapitest.Handler(t, mux).ServeHTTP(response, request)
	return response
}

func TestGetReportParsesFiltersAndReturnsTheReport(t *testing.T) {
	repo := &fakeRepo{}
	response := serve(t, repo, authn.Tester, "/v1/analytics?rulesVersion=8&since=2026-10-01T00:00:00Z&excludeFallback=true&leagueId=9d7a1d2c-6c43-4cf8-9a6e-0c5a1f3b2e10")
	var body map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil || response.Code != http.StatusOK {
		t.Fatalf("status %d body %s", response.Code, response.Body.String())
	}
	if body["rulesVersion"] != "8" || body["battles"] != 0.0 || body["models"] == nil || repo.filter.Since == nil || repo.filter.LeagueID == "" {
		t.Fatalf("body = %v, filter %+v", body, repo.filter)
	}
}

func TestGetReportErrors(t *testing.T) {
	for _, test := range []struct {
		name   string
		role   authn.Role
		target string
		err    error
		status int
	}{
		{"bad since", authn.Tester, "/v1/analytics?since=yesterday", nil, http.StatusBadRequest},
		{"bad fallback flag", authn.Tester, "/v1/analytics?excludeFallback=maybe", nil, http.StatusBadRequest},
		{"bad league", authn.Tester, "/v1/analytics?leagueId=league", nil, http.StatusBadRequest},
		{"service identity", authn.CI, "/v1/analytics", nil, http.StatusForbidden},
		{"storage", authn.Admin, "/v1/analytics", errors.New("database down"), http.StatusInternalServerError},
	} {
		if response := serve(t, &fakeRepo{err: test.err}, test.role, test.target); response.Code != test.status {
			t.Errorf("%s: status %d, want %d", test.name, response.Code, test.status)
		}
	}
}

func TestInvalidQueryResponseAcrossReports(t *testing.T) {
	for _, target := range []string{"/v1/analytics?since=bad", "/v1/analytics/elo?excludeFallback=bad", "/v1/analytics/elo?battleId=bad"} {
		response := serve(t, &fakeRepo{}, authn.Tester, target)
		var body struct{ Error apierror.ErrorBody }
		if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil || body.Error.Code != apierror.CodeInvalidRequest || body.Error.Message != "invalid analytics query" {
			t.Errorf("%s: unexpected error response %s", target, response.Body.String())
		}
	}
}

func TestEloDefaultAndExplicitFallback(t *testing.T) {
	result := analytics.EloResult{ID: "00000000-0000-4000-8000-0000000000aa", Fallback: true, Score: 1}
	result.Controllers[0] = game.ControllerConfig{Type: "model", ProfileID: "a"}
	repo := &fakeRepo{results: []analytics.EloResult{result}}
	read := func(query string) analytics.EloHistory {
		response := serve(t, repo, authn.Guest, "/v1/analytics/elo"+query)
		var history analytics.EloHistory
		if err := json.Unmarshal(response.Body.Bytes(), &history); err != nil || response.Code != 200 {
			t.Fatalf("history: %d %s", response.Code, response.Body.String())
		}
		return history
	}
	if h := read(""); h.ExcludedForFallback != 1 || h.Matches == nil || len(h.Matches) != 0 || repo.filter.RulesVersion != "9" {
		t.Fatalf("default selection: %+v", h)
	}
	if h := read("?excludeFallback=false&rulesVersion=all&battleId=" + result.ID); len(h.Matches) != 1 || !h.Matches[0].Fallback || repo.filter.MatchBattleRules || repo.filter.RulesVersion != "" {
		t.Fatalf("full selection: %+v", h)
	}
}

func TestEloQueryErrors(t *testing.T) {
	for _, test := range []struct {
		query  string
		role   authn.Role
		status int
	}{
		{"?excludeFallback=nope", authn.Admin, 400}, {"?battleId=bad", authn.Player, 400}, {"?leagueId=bad", authn.Player, 400},
		{"", authn.CI, 403}, {"", authn.Player, 500},
	} {
		got := serve(t, &fakeRepo{err: errors.New("storage")}, test.role, "/v1/analytics/elo"+test.query)
		if got.Code != test.status {
			t.Errorf("%+v: got %d", test, got.Code)
		}
	}
}
