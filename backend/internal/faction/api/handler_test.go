// Checks faction and ruleset HTTP responses, write validation, and service error mapping.

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/faction"
	factionservice "github.com/twhAuto/autonomous_battlefield/backend/internal/faction/service"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/game"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/apierror"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/httpapi"
	"github.com/twhAuto/autonomous_battlefield/backend/test/apicontract/openapitest"
)

func TestCreateFactionRoute(t *testing.T) {
	factionService := &fakeFactionService{}
	router := newFactionTestRouter(t, factionService)
	request := httptest.NewRequest(http.MethodPost, "/v1/factions", bytes.NewBufferString(
		`{"id":"7f22e693-bacd-46bb-b942-64fa613cd388","name":"Northwind","doctrine":"Hold the line"}`,
	))
	response := httptest.NewRecorder()

	router.ServeHTTP(response, request)

	if response.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusCreated)
	}
	if factionService.createdFaction == nil || factionService.createdFaction.Name != "Northwind" {
		t.Fatalf("created faction = %#v", factionService.createdFaction)
	}
}

func TestListFactionsReturnsJSON(t *testing.T) {
	factionService := &fakeFactionService{factions: []faction.Faction{
		{ID: "7f22e693-bacd-46bb-b942-64fa613cd388", Name: "Northwind", Emblem: "star"},
		{ID: "4db8d152-1e04-4d10-8824-859c6ed72878", Name: "Verdant Accord", Emblem: "star"},
	}}
	router := newFactionTestRouter(t, factionService)
	request := httptest.NewRequest(http.MethodGet, "/v1/factions", nil)
	response := httptest.NewRecorder()

	router.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusOK)
	}
	var body struct {
		Factions []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"factions"`
	}
	if err := json.NewDecoder(response.Body).Decode(&body); err != nil {
		t.Fatalf("decode response body: %v", err)
	}
	if len(body.Factions) != 2 || body.Factions[0].Name != "Northwind" {
		t.Fatalf("factions = %#v, want two ordered factions", body.Factions)
	}
}

func TestListRulesetsReturnsDesignCatalog(t *testing.T) {
	service := &fakeFactionService{rulesets: []game.Ruleset{{ID: "castle-siege-v1", DesignBudget: 120, Units: []game.UnitType{}, Upgrades: []game.Upgrade{}}}}
	router := newFactionTestRouter(t, service)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/v1/faction-rulesets", nil))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"designBudget":120`) {
		t.Fatalf("response = %d %s", response.Code, response.Body.String())
	}
}

func TestListFactionsReturnsEmptyArray(t *testing.T) {
	router := newFactionTestRouter(t, &fakeFactionService{})
	request := httptest.NewRequest(http.MethodGet, "/v1/factions", nil)
	response := httptest.NewRecorder()

	router.ServeHTTP(response, request)

	if body := response.Body.String(); body != `{"factions":[],"nextCursor":null}` {
		t.Fatalf("body = %q, want an empty JSON array", body)
	}
}

func TestListFactionsPassesThePageRequest(t *testing.T) {
	next := "next-page"
	service := &fakeFactionService{nextCursor: &next}
	router := newFactionTestRouter(t, service)
	for query, want := range map[string]factionservice.ListInput{
		"":                       {Limit: defaultPageSize},
		"?limit=100&cursor=here": {Limit: 100, Cursor: "here"},
	} {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/v1/factions"+query, nil))
		if response.Code != http.StatusOK || service.listInput != want || !strings.Contains(response.Body.String(), `"nextCursor":"next-page"`) {
			t.Fatalf("%q: status %d, input %+v, body %s", query, response.Code, service.listInput, response.Body)
		}
	}

	service.listErr = factionservice.ErrInvalidList
	for query, want := range map[string]int{"?limit=101": 101, "?limit=many": 0} {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/v1/factions"+query, nil))
		if response.Code != http.StatusBadRequest || service.listInput.Limit != want {
			t.Fatalf("%q: status %d, limit %d, want %d and %d", query, response.Code, service.listInput.Limit, http.StatusBadRequest, want)
		}
	}
}

func TestListFactionsMapsServiceErrors(t *testing.T) {
	response := httptest.NewRecorder()
	router := newFactionTestRouter(t, &fakeFactionService{listErr: errors.New("database unavailable")})
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/v1/factions", nil))
	if response.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusInternalServerError)
	}
}

func TestFactionNameRouteIsGone(t *testing.T) {
	response := httptest.NewRecorder()
	newFactionTestRouter(t, &fakeFactionService{}).ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/v1/factions/7f22e693-bacd-46bb-b942-64fa613cd388/name", nil))
	if response.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusNotFound)
	}
}

func TestCreateFactionErrors(t *testing.T) {
	tests := []struct {
		name        string
		body        string
		serviceErr  error
		wantStatus  int
		wantCode    apierror.ErrorCode
		wantMessage string
	}{
		{name: "malformed body", body: `{`, wantStatus: http.StatusBadRequest, wantCode: apierror.CodeInvalidRequest},
		{name: "trailing JSON", body: `{}` + `{}`, wantStatus: http.StatusBadRequest, wantCode: apierror.CodeInvalidRequest},
		{name: "invalid faction", body: `{}`, serviceErr: factionservice.ErrInvalidFaction, wantStatus: http.StatusBadRequest, wantCode: apierror.CodeInvalidRequest},
		{name: "duplicate faction", body: `{}`, serviceErr: factionservice.ErrFactionAlreadyExists, wantStatus: http.StatusConflict, wantCode: apierror.CodeAlreadyExists},
		{
			name:        "faction limit",
			body:        `{}`,
			serviceErr:  factionservice.ErrFactionLimitReached,
			wantStatus:  http.StatusConflict,
			wantCode:    apierror.CodeConflict,
			wantMessage: "players can own only one faction at a time",
		},
		{name: "repository failure", body: `{}`, serviceErr: errors.New("database unavailable"), wantStatus: http.StatusInternalServerError, wantCode: apierror.CodeInternal},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			factionService := &fakeFactionService{createErr: tt.serviceErr}
			handler := newFactionTestRouter(t, factionService)
			request := httptest.NewRequest(http.MethodPost, "/v1/factions", bytes.NewBufferString(tt.body))
			response := httptest.NewRecorder()

			handler.ServeHTTP(response, request)

			if response.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", response.Code, tt.wantStatus)
			}
			var envelope struct {
				Error apierror.ErrorBody `json:"error"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil {
				t.Fatalf("response is not a JSON error envelope: %v (%q)", err, response.Body.String())
			}
			if envelope.Error.Code != tt.wantCode {
				t.Fatalf("code = %q, want %q", envelope.Error.Code, tt.wantCode)
			}
			if tt.wantMessage != "" && envelope.Error.Message != tt.wantMessage {
				t.Fatalf("message = %q, want %q", envelope.Error.Message, tt.wantMessage)
			}
		})
	}
}

func TestDeleteFactionRouteAndErrors(t *testing.T) {
	id := "7f22e693-bacd-46bb-b942-64fa613cd388"
	service := &fakeFactionService{}
	response := httptest.NewRecorder()
	newFactionTestRouter(t, service).ServeHTTP(response, httptest.NewRequest(http.MethodDelete, "/v1/factions/"+id, nil))
	if response.Code != http.StatusNoContent || service.deletedID != id {
		t.Fatalf("status=%d deleted=%q", response.Code, service.deletedID)
	}

	for _, test := range []struct {
		err    error
		status int
	}{{factionservice.ErrInvalidFaction, http.StatusBadRequest}, {factionservice.ErrFactionNotFound, http.StatusNotFound}, {errors.New("database unavailable"), http.StatusInternalServerError}} {
		service := &fakeFactionService{deleteErr: test.err}
		response := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodDelete, "/v1/factions/"+id, nil)
		newFactionTestRouter(t, service).ServeHTTP(response, request)
		if response.Code != test.status {
			t.Fatalf("error=%v status=%d want=%d", test.err, response.Code, test.status)
		}
	}
}

type fakeFactionService struct {
	createdFaction *factionservice.ProfileInput
	createErr      error
	updatedFaction factionservice.ProfileInput
	updateErr      error
	factions       []faction.Faction
	rulesets       []game.Ruleset
	nextCursor     *string
	listInput      factionservice.ListInput
	listErr        error
	deletedID      string
	deleteErr      error
}

func newFactionTestRouter(t *testing.T, factions factionservice.Service) http.Handler {
	t.Helper()
	return openapitest.Handler(t, httpapi.NewRouter(NewHandler(factions)))
}

func (s *fakeFactionService) ListRulesets() []game.Ruleset { return s.rulesets }

func (s *fakeFactionService) UpdateFaction(_ context.Context, input factionservice.ProfileInput) error {
	s.updatedFaction = input
	return s.updateErr
}

func (s *fakeFactionService) ListFactions(_ context.Context, input factionservice.ListInput) (factionservice.Page, error) {
	s.listInput = input
	return factionservice.Page{Factions: s.factions, NextCursor: s.nextCursor}, s.listErr
}

func (s *fakeFactionService) CreateFaction(_ context.Context, input factionservice.ProfileInput) error {
	s.createdFaction = &input
	return s.createErr
}

func (s *fakeFactionService) DeleteFaction(_ context.Context, id string) error {
	s.deletedID = id
	return s.deleteErr
}

func TestProfileRoutesCarryEmblem(t *testing.T) {
	for _, method := range []string{http.MethodPost, http.MethodPut} {
		s := &fakeFactionService{}
		path := "/v1/factions"
		if method == http.MethodPut {
			path += "/7f22e693-bacd-46bb-b942-64fa613cd388"
		}
		response := httptest.NewRecorder()
		body := `{"name":"A","doctrine":"Scout","emblem":"wolf"}`
		if method == http.MethodPost {
			body = `{"id":"7f22e693-bacd-46bb-b942-64fa613cd388","name":"A","doctrine":"Scout","emblem":"wolf"}`
		}
		newFactionTestRouter(t, s).ServeHTTP(response, httptest.NewRequest(method, path, strings.NewReader(body)))
		got := s.updatedFaction.Emblem
		if s.createdFaction != nil {
			got = s.createdFaction.Emblem
		}
		if response.Code >= 300 || got != "wolf" {
			t.Fatalf("%s: %d, emblem=%q", method, response.Code, got)
		}
	}
	s := &fakeFactionService{factions: []faction.Faction{{ID: "7f22e693-bacd-46bb-b942-64fa613cd388", Name: "A", Emblem: "moon"}}}
	response := httptest.NewRecorder()
	newFactionTestRouter(t, s).ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/v1/factions", nil))
	if !strings.Contains(response.Body.String(), `"emblem":"moon"`) {
		t.Fatal(response.Body.String())
	}
}
