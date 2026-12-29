// Package metrics records served HTTP requests and exposes every registered Prometheus
// metric. Metric labels must describe a finite set of values; identifiers such as
// request IDs do not belong here.
package metrics

import (
	"net/http"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

var (
	httpRequests = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: "battlefield",
		Subsystem: "http_server",
		Name:      "requests_total",
		Help:      "Total API HTTP requests by method, normalized route, and response code.",
	}, []string{"method", "route", "code"})
	httpRequestDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Namespace: "battlefield",
		Subsystem: "http_server",
		Name:      "request_duration_seconds",
		Help:      "API HTTP request duration by method, normalized route, and success/error outcome.",
		Buckets:   []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5},
	}, []string{"method", "route", "outcome"})
)

func init() {
	prometheus.MustRegister(
		httpRequests,
		httpRequestDuration,
	)
}

// Handler exposes every metric in the default registry: the ones here, those the
// application's own packages register, and the Go and process collectors.
func Handler() http.Handler {
	return promhttp.HandlerFor(prometheus.DefaultGatherer, promhttp.HandlerOpts{EnableOpenMetrics: true})
}

// ObserveHTTPRequest records one served API request under its route pattern, or
// "unmatched" when no route matched.
func ObserveHTTPRequest(method, route string, code int, duration time.Duration) {
	if route == "" {
		route = "unmatched"
	}
	method = requestMethod(method)
	httpRequests.WithLabelValues(method, route, strconv.Itoa(code)).Inc()
	httpRequestDuration.WithLabelValues(method, route, requestOutcome(code)).Observe(duration.Seconds())
}

// standardMethods are the request methods kept as metric labels.
var standardMethods = map[string]bool{
	http.MethodGet: true, http.MethodHead: true, http.MethodPost: true,
	http.MethodPut: true, http.MethodPatch: true, http.MethodDelete: true,
	http.MethodConnect: true, http.MethodOptions: true, http.MethodTrace: true,
}

// requestMethod collapses any non-standard method to "other". The server accepts any
// method token a client sends, so a raw label would let callers create series without
// limit.
func requestMethod(method string) string {
	if standardMethods[method] {
		return method
	}
	return "other"
}

// requestOutcome collapses a response code into a bounded success/error label so
// latency can be measured over served requests without multiplying histogram
// series by every status code. A fast 5xx must not read as a fast success.
func requestOutcome(code int) string {
	if code >= 500 {
		return "error"
	}
	return "success"
}
