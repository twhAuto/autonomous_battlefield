package openapitest

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const sample = `
paths:
  /v1/items/{id}:
    parameters:
      - {name: id, in: path, required: true, schema: {type: integer}}
    get:
      parameters:
        - {$ref: '#/components/parameters/Limit'}
      responses:
        '200': {content: {application/json: {schema: {$ref: '#/components/schemas/Item'}}}}
        '404': {$ref: '#/components/responses/Missing'}
    put:
      requestBody:
        content:
          application/json:
            schema: {type: object, additionalProperties: false, required: [name], properties: {name: {type: string}}}
      responses:
        '204': {description: Saved.}
components:
  parameters:
    Limit: {name: limit, in: query, schema: {type: integer, maximum: 10}}
  responses:
    Missing: {content: {application/json: {schema: {type: object, required: [error], properties: {error: {type: string}}}}}}
  schemas:
    Named: {type: object, required: [name], properties: {name: {type: string}}}
    Item:
      allOf:
        - {$ref: '#/components/schemas/Named'}
        - type: object
          properties:
            tags: {type: array, items: {type: object, properties: {label: {type: string}}}}
            data: {type: object, additionalProperties: true}
`

func TestCheckComparesAnExchangeWithTheDocument(t *testing.T) {
	document, err := parse([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name, request, sent string
		status              int
		body, problem       string
	}{
		{"documented response", "GET /v1/items/1?limit=5", "", 200, `{"name":"a","tags":[{"label":"b"}],"data":{"free":1}}`, ""},
		{"documented error", "GET /v1/items/1", "", 404, `{"error":"gone"}`, ""},
		{"added field", "GET /v1/items/1", "", 200, `{"name":"a","extra":1}`, "at '/extra'"},
		{"added nested field", "GET /v1/items/1", "", 200, `{"name":"a","tags":[{"extra":1}]}`, "at '/tags/0/extra'"},
		{"renamed field", "GET /v1/items/1", "", 200, `{"title":"a"}`, "missing property 'name'"},
		{"null field", "GET /v1/items/1", "", 200, `{"name":"a","tags":null}`, "at '/tags': got null"},
		{"two values", "GET /v1/items/1", "", 200, `{"name":"a"}{}`, "not one JSON value"},
		{"undocumented status", "GET /v1/items/1", "", 409, `{"error":"busy"}`, "status is not documented"},
		{"undocumented route", "GET /v1/others", "", 200, `{}`, "no such operation"},
		{"refused route", "GET /v1/others", "", 404, `{}`, ""},
		{"undeclared query parameter", "GET /v1/items/1?sort=up", "", 200, `{"name":"a"}`, `query parameter "sort" is not declared`},
		{"invalid query parameter", "GET /v1/items/1?limit=many", "", 200, `{"name":"a"}`, `query parameter "limit"`},
		{"invalid path parameter", "GET /v1/items/one", "", 200, `{"name":"a"}`, `path parameter "id"`},
		{"refused parameters", "GET /v1/items/one?limit=many", "", 404, `{"error":"gone"}`, ""},
		{"documented request", "PUT /v1/items/1", `{"name":"a"}`, 204, "", ""},
		{"accepted unknown field", "PUT /v1/items/1", `{"name":"a","extra":1}`, 204, "", "request body"},
		{"undocumented request body", "GET /v1/items/1", `{}`, 200, `{"name":"a"}`, "none is documented"},
		{"undocumented response body", "PUT /v1/items/1", `{"name":"a"}`, 204, `{}`, "none is documented"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			method, target, _ := strings.Cut(tt.request, " ")
			response := httptest.NewRecorder()
			response.Header().Set("Content-Type", "application/json; charset=utf-8")
			response.WriteHeader(tt.status)
			response.Body.WriteString(tt.body)
			err := document.check(httptest.NewRequest(method, target, nil), []byte(tt.sent), response)
			if (err == nil) != (tt.problem == "") || err != nil && !strings.Contains(err.Error(), tt.problem) {
				t.Fatalf("check() = %v, want %q", err, tt.problem)
			}
		})
	}
}

func TestCheckRequiresJSON(t *testing.T) {
	document, err := parse([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	response.Body.WriteString(`{"name":"a"}`)
	if err := document.check(httptest.NewRequest("GET", "/v1/items/1", nil), nil, response); err == nil {
		t.Fatal("a response without a JSON content type passed")
	}
}

func TestParseRejectsAnUnusableDocument(t *testing.T) {
	for name, raw := range map[string]string{
		"not YAML":          "\t",
		"no operations":     "paths: {}",
		"missing schema":    "paths: {/v1/a: {get: {responses: {'200': {content: {application/json: {schema: {$ref: '#/nowhere'}}}}}}}}",
		"status range":      "paths: {/v1/a: {get: {responses: {2XX: {description: Any.}}}}}",
		"invalid parameter": "paths: {/v1/a: {get: {parameters: [{name: a, in: query, schema: {type: 1}}], responses: {}}}}",
	} {
		if _, err := parse([]byte(raw)); err == nil {
			t.Errorf("%s: parse() returned no error", name)
		}
	}
}

// reporter collects the failures that Handler reports.
type reporter struct {
	testing.TB
	failures []string
}

func (r *reporter) Errorf(format string, arguments ...any) {
	r.failures = append(r.failures, fmt.Sprintf(format, arguments...))
}

func TestHandlerReportsAndPassesTheExchangeOn(t *testing.T) {
	report := &reporter{TB: t}
	handler := Handler(report, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("X-Body", string(body))
		w.WriteHeader(http.StatusTeapot)
		_, _ = io.WriteString(w, "short and stout")
	}))
	for path, failures := range map[string]int{"/healthz": 0, "/v1/auth/login": 1} {
		report.failures = nil
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest("POST", path, strings.NewReader("tea")))
		if response.Code != http.StatusTeapot || response.Body.String() != "short and stout" || response.Header().Get("X-Body") != "tea" {
			t.Errorf("%s: response = %d %v %s, want the handler's own", path, response.Code, response.Header(), response.Body)
		}
		if len(report.failures) != failures {
			t.Errorf("%s: failures = %q, want %d", path, report.failures, failures)
		}
	}
}

// A handler can answer without reading a body that it does not expect.
func TestHandlerChecksABodyThatTheHandlerIgnores(t *testing.T) {
	report := &reporter{TB: t}
	handler := Handler(report, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"enabled":true,"authenticated":true,"mode":"cloudflare"}`)
	}))
	for body, failures := range map[string]int{"": 0, "null": 1} {
		report.failures = nil
		handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/v1/auth/session", strings.NewReader(body)))
		if len(report.failures) != failures {
			t.Errorf("body %q: failures = %q, want %d", body, report.failures, failures)
		}
	}
}
