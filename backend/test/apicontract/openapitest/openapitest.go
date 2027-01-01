// Package openapitest checks the requests and responses of API tests against
// docs/architecture/openapi.yaml, so a body that differs from the document fails the
// test that exercised it.
package openapitest

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// Handler wraps an API handler and fails the test for every /v1 exchange that openapi.yaml
// does not describe. A response field the document does not declare is an error. Requests
// are checked only when the handler accepted them, because tests send invalid ones on
// purpose. Headers are not checked: handler tests run without the middleware that requires
// Origin.
func Handler(t testing.TB, next http.Handler) http.Handler {
	t.Helper()
	document, err := load()
	if err != nil {
		t.Fatalf("load the OpenAPI document: %v", err)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/v1/") {
			next.ServeHTTP(w, r)
			return
		}
		var sent bytes.Buffer
		request := r.WithContext(r.Context())
		if r.Body != nil {
			request.Body = teeBody{io.TeeReader(r.Body, &sent), r.Body}
		}
		recorder := httptest.NewRecorder()
		next.ServeHTTP(recorder, request)
		if err := document.check(r, sent.Bytes(), recorder); err != nil {
			t.Errorf("%s %s answered %d, which openapi.yaml does not describe: %v", r.Method, r.URL, recorder.Code, err)
		}
		replay(w, recorder)
	})
}

// teeBody copies what the handler reads and still closes the original body.
type teeBody struct {
	io.Reader
	io.Closer
}

func replay(w http.ResponseWriter, recorder *httptest.ResponseRecorder) {
	for name, values := range recorder.Result().Header {
		w.Header()[name] = values
	}
	w.WriteHeader(recorder.Code)
	_, _ = w.Write(recorder.Body.Bytes())
}

func (d *document) check(r *http.Request, sent []byte, response *httptest.ResponseRecorder) error {
	operation := d.operationFor(r)
	accepted := response.Code < http.StatusBadRequest
	if operation == nil {
		if accepted {
			return errors.New("the document has no such operation")
		}
		return nil // The router refused a route that does not exist.
	}
	var problems []error
	if accepted {
		problems = append(problems, operation.checkParameters(r), operation.checkRequestBody(sent))
	}
	problems = append(problems, operation.checkResponse(response))
	return errors.Join(problems...)
}

func (d *document) operationFor(r *http.Request) *operation {
	_, pattern := d.routes.Handler(r)
	return d.operations[pattern]
}

// checkParameters validates the path and query values. A query parameter the document does
// not declare is an error, because the handler accepted it.
func (o *operation) checkParameters(r *http.Request) error {
	var problems []error
	path := pathValues(o.path, r.URL.EscapedPath())
	query := r.URL.Query()
	for _, parameter := range o.parameters {
		switch parameter.in {
		case "path":
			problems = append(problems, parameter.check(path[parameter.name]))
		case "query":
			for _, value := range query[parameter.name] {
				problems = append(problems, parameter.check(value))
			}
			if parameter.required && !query.Has(parameter.name) {
				problems = append(problems, fmt.Errorf("query parameter %q is required but the handler accepted the request without it", parameter.name))
			}
			query.Del(parameter.name)
		}
	}
	for name := range query {
		problems = append(problems, fmt.Errorf("query parameter %q is not declared", name))
	}
	return errors.Join(problems...)
}

// pathValues reads the {name} segments of the template from an escaped path.
func pathValues(template, path string) map[string]string {
	values := map[string]string{}
	actual := strings.Split(path, "/")
	for index, part := range strings.Split(template, "/") {
		if name, found := strings.CutPrefix(part, "{"); found && index < len(actual) {
			values[strings.TrimSuffix(name, "}")], _ = url.PathUnescape(actual[index])
		}
	}
	return values
}

// check validates a text value, reading it as the number or boolean the schema asks for.
func (p parameter) check(text string) error {
	var value any = text
	if p.scalar {
		if decoded, err := jsonschema.UnmarshalJSON(strings.NewReader(text)); err == nil {
			value = decoded
		}
	}
	if err := p.schema.Validate(value); err != nil {
		return fmt.Errorf("%s parameter %q: %w", p.in, p.name, err)
	}
	return nil
}

func (o *operation) checkRequestBody(sent []byte) error {
	if o.requestBody == nil {
		if len(bytes.TrimSpace(sent)) > 0 {
			return errors.New("the handler read a request body, but none is documented")
		}
		return nil
	}
	if err := validateJSON(o.requestBody, sent); err != nil {
		return fmt.Errorf("request body: %w", err)
	}
	return nil
}

func (o *operation) checkResponse(response *httptest.ResponseRecorder) error {
	body, found := o.responses[response.Code]
	if !found {
		return errors.New("the status is not documented for this operation")
	}
	if body.documented == nil {
		if response.Body.Len() > 0 {
			return errors.New("the response has a body, but none is documented")
		}
		return nil
	}
	if contentType := response.Result().Header.Get("Content-Type"); !isJSON(contentType) {
		return fmt.Errorf("content type %q, want application/json", contentType)
	}
	for _, schema := range []*jsonschema.Schema{body.documented, body.strict} {
		if err := validateJSON(schema, response.Body.Bytes()); err != nil {
			return fmt.Errorf("response body: %w", err)
		}
	}
	return nil
}

func isJSON(contentType string) bool {
	mediaType, _, _ := strings.Cut(contentType, ";")
	return strings.TrimSpace(mediaType) == "application/json"
}

func validateJSON(schema *jsonschema.Schema, body []byte) error {
	if !json.Valid(body) {
		return fmt.Errorf("not one JSON value: %q", body)
	}
	value, err := jsonschema.UnmarshalJSON(bytes.NewReader(body))
	if err != nil {
		return err
	}
	return schema.Validate(value)
}
