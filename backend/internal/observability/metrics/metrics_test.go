// Checks HTTP metrics are recorded with bounded labels and exposed through the
// Prometheus handler.

package metrics

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestHTTPMetricsAreRecordedAndExposed(t *testing.T) {
	ObserveHTTPRequest(http.MethodGet, "", http.StatusNotFound, 2*time.Millisecond)
	ObserveHTTPRequest(http.MethodPost, "POST /v1/battles", http.StatusAccepted, 3*time.Millisecond)
	ObserveHTTPRequest(http.MethodGet, "GET /v1/battles", http.StatusInternalServerError, time.Millisecond)

	response := httptest.NewRecorder()
	Handler().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("metrics status = %d, want %d", response.Code, http.StatusOK)
	}
	for _, metric := range []string{
		"battlefield_http_server_requests_total",
		`route="unmatched"`,
		`battlefield_http_server_request_duration_seconds_count{method="GET",outcome="error",route="GET /v1/battles"} 1`,
		`battlefield_http_server_request_duration_seconds_count{method="POST",outcome="success",route="POST /v1/battles"} 1`,
		"go_goroutines",
	} {
		if !strings.Contains(response.Body.String(), metric) {
			t.Fatalf("metrics output does not contain %q", metric)
		}
	}
}

func TestNonStandardMethodsShareOneLabel(t *testing.T) {
	for _, method := range []string{"BREW", "brew", "PROPFIND", strings.Repeat("X", 4096)} {
		ObserveHTTPRequest(method, "", http.StatusMethodNotAllowed, time.Millisecond)
	}
	ObserveHTTPRequest(http.MethodPatch, "", http.StatusMethodNotAllowed, time.Millisecond)

	response := httptest.NewRecorder()
	Handler().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	body := response.Body.String()
	if !strings.Contains(body, `battlefield_http_server_requests_total{code="405",method="other",route="unmatched"} 4`) {
		t.Fatalf("non-standard methods not collapsed:\n%s", body)
	}
	if !strings.Contains(body, `battlefield_http_server_requests_total{code="405",method="PATCH",route="unmatched"} 1`) {
		t.Fatal("standard method lost its label")
	}
	for _, leaked := range []string{"BREW", "brew", "PROPFIND", "XXXX"} {
		if strings.Contains(body, leaked) {
			t.Fatalf("method %q became a label", leaked)
		}
	}
}
