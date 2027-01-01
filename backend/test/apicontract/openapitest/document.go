// Loads the OpenAPI document and compiles the schemas of each operation.

package openapitest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"go.yaml.in/yaml/v3"
)

const mediaType = "application/json"

type object = map[string]any

// document holds the operations by "METHOD /path". The paths use the ServeMux pattern
// syntax, so routes resolves a request the way the API's own router does.
type document struct {
	routes     *http.ServeMux
	operations map[string]*operation
}

type operation struct {
	path        string
	parameters  []parameter
	requestBody *jsonschema.Schema
	// responses has an entry for each documented status; its schemas are nil without a body.
	responses map[int]responseBody
}

// responseBody holds both readings of one schema. A property that fails its own schema
// also counts as undeclared in the strict reading, so that reading is used only for a body
// that is otherwise valid.
type responseBody struct {
	documented, strict *jsonschema.Schema
}

type parameter struct {
	in, name string
	required bool
	// scalar marks a number or boolean, which a URL carries as text.
	scalar bool
	schema *jsonschema.Schema
}

var load = sync.OnceValues(func() (*document, error) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return nil, fmt.Errorf("cannot locate the source file")
	}
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(file), "..", "..", "..", "..", "docs", "architecture", "openapi.yaml"))
	if err != nil {
		return nil, err
	}
	return parse(raw)
})

func parse(raw []byte) (*document, error) {
	documented, err := newSchemas(raw, false)
	if err != nil {
		return nil, err
	}
	strict, err := newSchemas(raw, true)
	if err != nil {
		return nil, err
	}
	result := &document{routes: http.NewServeMux(), operations: map[string]*operation{}}
	paths, _ := documented.root["paths"].(object)
	for path, item := range paths {
		item, _ := item.(object)
		for method := range item {
			if method == "parameters" {
				continue
			}
			operation, err := compileOperation(documented, strict, path, method)
			if err != nil {
				return nil, fmt.Errorf("%s %s: %w", strings.ToUpper(method), path, err)
			}
			pattern := strings.ToUpper(method) + " " + path
			result.operations[pattern] = operation
			result.routes.Handle(pattern, http.NotFoundHandler())
		}
	}
	if len(result.operations) == 0 {
		return nil, fmt.Errorf("the document has no operations")
	}
	return result, nil
}

func compileOperation(documented, strict *schemas, path, method string) (*operation, error) {
	result := &operation{path: path, responses: map[int]responseBody{}}
	var err error
	for _, location := range [][]string{{"paths", path, "parameters"}, {"paths", path, method, "parameters"}} {
		declared, _ := documented.at(location).([]any)
		for index := range declared {
			parameter, err := documented.parameter(append(slices.Clone(location), strconv.Itoa(index)))
			if err != nil {
				return nil, err
			}
			result.parameters = append(result.parameters, parameter)
		}
	}
	result.requestBody, err = documented.body([]string{"paths", path, method, "requestBody"})
	if err != nil {
		return nil, err
	}
	responses, _ := documented.at([]string{"paths", path, method, "responses"}).(object)
	for code := range responses {
		status, err := strconv.Atoi(code)
		if err != nil {
			return nil, fmt.Errorf("response %q is not a status code", code)
		}
		location := []string{"paths", path, method, "responses", code}
		var body responseBody
		if body.documented, err = documented.body(location); err != nil {
			return nil, err
		}
		if body.strict, err = strict.body(location); err != nil {
			return nil, err
		}
		result.responses[status] = body
	}
	return result, nil
}

// schemas compiles the schemas of one reading of the document.
type schemas struct {
	root     object
	compiler *jsonschema.Compiler
}

const resource = "file:///openapi.yaml"

// newSchemas reads the document. In the strict reading, an object may hold only the
// properties its schema declares.
func newSchemas(raw []byte, strict bool) (*schemas, error) {
	var parsed object
	if err := yaml.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	// The validator takes the value types of its own JSON decoder.
	encoded, err := json.Marshal(parsed)
	if err != nil {
		return nil, err
	}
	decoded, err := jsonschema.UnmarshalJSON(bytes.NewReader(encoded))
	if err != nil {
		return nil, err
	}
	root, _ := decoded.(object)
	if strict {
		closeObjects(root)
	}
	compiler := jsonschema.NewCompiler()
	compiler.DefaultDraft(jsonschema.Draft2020)
	compiler.AssertFormat()
	if err := compiler.AddResource(resource, root); err != nil {
		return nil, err
	}
	return &schemas{root: root, compiler: compiler}, nil
}

// closeObjects makes every object in the document reject undeclared properties. It adds
// the rule where a value is described rather than inside the schema, so the parts of an
// allOf still see each other's properties.
func closeObjects(node any) {
	switch node := node.(type) {
	case object:
		for key, child := range node {
			closeObjects(child)
			switch key {
			case "schema", "items", "additionalProperties":
				closeObject(child)
			case "properties":
				properties, _ := child.(object)
				for _, property := range properties {
					closeObject(property)
				}
			}
		}
	case []any:
		for _, child := range node {
			closeObjects(child)
		}
	}
}

func closeObject(schema any) {
	if schema, ok := schema.(object); ok {
		schema["unevaluatedProperties"] = false
	}
}

func (s *schemas) parameter(location []string) (parameter, error) {
	location, node := s.follow(location)
	schema, err := s.compile(append(location, "schema"))
	if err != nil {
		return parameter{}, err
	}
	result := parameter{schema: schema}
	result.in, _ = node["in"].(string)
	result.name, _ = node["name"].(string)
	result.required, _ = node["required"].(bool)
	if schema.Types != nil {
		result.scalar = !slices.Contains(schema.Types.ToStrings(), "string")
	}
	return result, nil
}

// body compiles the JSON schema of a request or response, or returns nil without one.
func (s *schemas) body(location []string) (*jsonschema.Schema, error) {
	location, node := s.follow(location)
	if node["content"] == nil {
		return nil, nil
	}
	return s.compile(append(location, "content", mediaType, "schema"))
}

func (s *schemas) compile(location []string) (*jsonschema.Schema, error) {
	escape := strings.NewReplacer("~", "~0", "/", "~1")
	pointer := resource + "#"
	for _, part := range location {
		pointer += "/" + url.PathEscape(escape.Replace(part))
	}
	return s.compiler.Compile(pointer)
}

// follow resolves a reference to a parameter, request body or response. References inside
// schemas are the validator's work.
func (s *schemas) follow(location []string) ([]string, object) {
	node, _ := s.at(location).(object)
	for node["$ref"] != nil {
		reference, _ := node["$ref"].(string)
		location = strings.Split(strings.TrimPrefix(reference, "#/"), "/")
		node, _ = s.at(location).(object)
	}
	return slices.Clone(location), node
}

func (s *schemas) at(location []string) any {
	var current any = s.root
	for _, part := range location {
		switch node := current.(type) {
		case object:
			current = node[part]
		case []any:
			index, err := strconv.Atoi(part)
			if err != nil || index >= len(node) {
				return nil
			}
			current = node[index]
		default:
			return nil
		}
	}
	return current
}
