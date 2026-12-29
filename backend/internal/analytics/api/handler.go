// Serves the analytics report and translates its query parameters.

package api

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	analyticsservice "github.com/twhAuto/autonomous_battlefield/backend/internal/analytics/service"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/apierror"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/httpapi"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/identity/authn"
)

type Handler struct {
	analytics *analyticsservice.Service
}

func NewHandler(analytics *analyticsservice.Service) *Handler {
	return &Handler{analytics: analytics}
}

func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/analytics", h.GetReport)
	mux.HandleFunc("GET /v1/analytics/elo", h.GetElo)
}

func (h *Handler) GetReport(w http.ResponseWriter, r *http.Request) {
	query, ok := parseQuery(r, false)
	if !ok {
		writeReport(w, r, nil, analyticsservice.ErrInvalidQuery)
		return
	}
	report, err := h.analytics.Report(r.Context(), query)
	writeReport(w, r, report, err)
}

func (h *Handler) GetElo(w http.ResponseWriter, r *http.Request) {
	query, ok := parseQuery(r, true)
	if !ok {
		writeReport(w, r, nil, analyticsservice.ErrInvalidQuery)
		return
	}
	history, err := h.analytics.Elo(r.Context(), query, r.URL.Query().Get("battleId"))
	writeReport(w, r, history, err)
}

func writeReport(w http.ResponseWriter, r *http.Request, report any, err error) {
	switch {
	case errors.Is(err, authn.ErrForbidden):
		apierror.Write(w, r, http.StatusForbidden, "permission denied")
	case errors.Is(err, analyticsservice.ErrInvalidQuery):
		apierror.Write(w, r, http.StatusBadRequest, "invalid analytics query")
	case err != nil:
		slog.ErrorContext(r.Context(), "analytics_report_failed", "request_id", httpapi.RequestID(r.Context()), "error", err)
		apierror.Write(w, r, http.StatusInternalServerError, "could not build analytics report")
	default:
		_ = httpapi.WriteJSON(w, http.StatusOK, report)
	}
}

func parseQuery(r *http.Request, excludeFallback bool) (analyticsservice.Query, bool) {
	values := r.URL.Query()
	query := analyticsservice.Query{ExcludeFallback: excludeFallback, LeagueID: values.Get("leagueId"), RulesVersion: values.Get("rulesVersion")}
	if raw := values.Get("since"); raw != "" {
		since, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			return query, false
		}
		query.Since = &since
	}
	if raw := values.Get("excludeFallback"); raw != "" {
		exclude, err := strconv.ParseBool(raw)
		if err != nil {
			return query, false
		}
		query.ExcludeFallback = exclude
	}
	return query, true
}
