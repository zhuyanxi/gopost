// Package importer converts OpenAPI 3.x and Swagger 2.0 documents into
// GoPost collections of executable HTTP requests.
package importer

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/getkin/kin-openapi/openapi2"
	"github.com/getkin/kin-openapi/openapi2conv"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/gopost/gopost/internal/model"
	"github.com/gopost/gopost/internal/store"
	"gopkg.in/yaml.v3"
)

// Result summarizes an import operation.
type Result struct {
	Collection *model.Collection
	Requests   []model.Request
	Skipped    int
}

// Import parses a JSON or YAML OpenAPI/Swagger document, builds a collection
// with one HTTP request per operation and persists it through the store.
func Import(st *store.Store, data []byte, nameOverride string) (*Result, error) {
	doc, err := parseDocument(data)
	if err != nil {
		return nil, err
	}

	name := nameOverride
	if strings.TrimSpace(name) == "" {
		if doc.Info != nil && doc.Info.Title != "" {
			name = doc.Info.Title
		} else {
			name = "Imported API"
		}
	}

	baseURL := firstServerURL(doc)
	coll := &model.Collection{
		ID:          fmt.Sprintf("col_%d", nowNano()),
		Name:        name,
		Description: doc.Info.Description,
		Source:      "openapi",
	}
	if err := st.CreateCollection(coll); err != nil {
		return nil, fmt.Errorf("create collection: %w", err)
	}

	res := &Result{Collection: coll, Requests: []model.Request{}}
	if doc.Paths == nil {
		return res, nil
	}

	for _, path := range doc.Paths.InMatchingOrder() {
		item := doc.Paths.Find(path)
		if item == nil {
			continue
		}
		ops := []struct {
			method string
			op     *openapi3.Operation
		}{
			{"GET", item.Get}, {"POST", item.Post}, {"PUT", item.Put},
			{"PATCH", item.Patch}, {"DELETE", item.Delete},
			{"HEAD", item.Head}, {"OPTIONS", item.Options},
		}
		for _, entry := range ops {
			if entry.op == nil {
				continue
			}
			req, err := buildRequest(coll.ID, baseURL, path, entry.method, entry.op, item.Parameters)
			if err != nil {
				res.Skipped++
				continue
			}
			if err := st.SaveRequest(req); err != nil {
				res.Skipped++
				continue
			}
			res.Requests = append(res.Requests, *req)
		}
	}
	return res, nil
}

// parseDocument detects Swagger 2.0 vs OpenAPI 3.x and returns an openapi3.T.
func parseDocument(data []byte) (*openapi3.T, error) {
	var probe struct {
		Swagger string `json:"swagger" yaml:"swagger"`
		OpenAPI string `json:"openapi" yaml:"openapi"`
	}
	if err := yaml.Unmarshal(data, &probe); err != nil {
		return nil, fmt.Errorf("parse spec header: %w", err)
	}
	if strings.HasPrefix(probe.Swagger, "2") {
		return parseSwagger2(data)
	}
	if probe.OpenAPI == "" && probe.Swagger == "" {
		return nil, fmt.Errorf("not an OpenAPI/Swagger document (missing openapi/swagger field)")
	}
	loader := openapi3.NewLoader()
	doc, err := loader.LoadFromData(data)
	if err != nil {
		return nil, fmt.Errorf("load OpenAPI document: %w", err)
	}
	return doc, nil
}

func parseSwagger2(data []byte) (*openapi3.T, error) {
	var doc2 openapi2.T
	// YAML is a superset of JSON; normalize to JSON for the struct tags.
	var generic any
	if err := yaml.Unmarshal(data, &generic); err != nil {
		return nil, fmt.Errorf("parse swagger yaml: %w", err)
	}
	jsonBytes, err := json.Marshal(generic)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(jsonBytes, &doc2); err != nil {
		return nil, fmt.Errorf("parse swagger 2.0: %w", err)
	}
	doc3, err := openapi2conv.ToV3(&doc2)
	if err != nil {
		return nil, fmt.Errorf("convert swagger 2.0: %w", err)
	}
	return doc3, nil
}

func firstServerURL(doc *openapi3.T) string {
	if len(doc.Servers) > 0 && doc.Servers[0] != nil {
		return strings.TrimRight(doc.Servers[0].URL, "/")
	}
	return ""
}

func buildRequest(collectionID, baseURL, path, method string, op *openapi3.Operation, itemParams openapi3.Parameters) (*model.Request, error) {
	req := model.NewRequest(collectionID, model.ProtocolHTTP)
	name := op.OperationID
	if name == "" {
		name = op.Summary
	}
	if name == "" {
		name = method + " " + path
	}
	req.Name = name

	// Merge operation-level and path-level parameters, de-duplicated by name+in.
	params := append(openapi3.Parameters{}, itemParams...)
	params = append(params, op.Parameters...)

	headers := []model.KeyValue{}
	query := []model.KeyValue{}
	url := baseURL + expandPathParams(path, params)
	seen := map[string]bool{}
	for _, ref := range params {
		if ref == nil || ref.Value == nil {
			continue
		}
		p := ref.Value
		key := p.In + ":" + p.Name
		if seen[key] {
			continue
		}
		seen[key] = true
		value := exampleForSchema(p.Schema, p.Example)
		pair := model.KeyValue{Key: p.Name, Value: value, Enabled: true}
		switch p.In {
		case "header":
			headers = append(headers, pair)
		case "query":
			query = append(query, pair)
		}
	}

	kind := model.BodyNone
	body := ""
	if op.RequestBody != nil && op.RequestBody.Value != nil {
		rb := op.RequestBody.Value
		// Prefer application/json media type.
		mtNames := make([]string, 0, len(rb.Content))
		for k := range rb.Content {
			mtNames = append(mtNames, k)
		}
		sort.Strings(mtNames)
		chosen := ""
		for _, k := range mtNames {
			if strings.Contains(k, "json") {
				chosen = k
				break
			}
		}
		if chosen == "" && len(mtNames) > 0 {
			chosen = mtNames[0]
		}
		if mt := rb.Content[chosen]; mt != nil {
			if mt.Example != nil {
				body = fmt.Sprint(mt.Example)
			} else {
				body = buildJSONExample(mt.Schema)
			}
			if strings.Contains(chosen, "json") {
				kind = model.BodyJSON
				headers = append(headers, model.KeyValue{Key: "Content-Type", Value: chosen, Enabled: true})
			} else {
				kind = model.BodyText
			}
		}
	}

	req.HTTP = &model.HTTPRequest{
		Method:   model.HTTPMethod(strings.ToUpper(method)),
		URL:      url,
		Headers:  headers,
		Query:    query,
		BodyKind: kind,
		Body:     body,
	}
	return req, nil
}

func expandPathParams(path string, params openapi3.Parameters) string {
	for _, ref := range params {
		if ref == nil || ref.Value == nil || ref.Value.In != "path" {
			continue
		}
		p := ref.Value
		value := exampleForSchema(p.Schema, p.Example)
		if value == "" {
			value = "{" + p.Name + "}"
		}
		path = strings.ReplaceAll(path, "{"+p.Name+"}", value)
	}
	return path
}

func exampleForSchema(ref *openapi3.SchemaRef, override any) string {
	if override != nil {
		return fmt.Sprint(override)
	}
	if ref == nil || ref.Value == nil {
		return ""
	}
	if ref.Value.Example != nil {
		return fmt.Sprint(ref.Value.Example)
	}
	switch schemaType(ref.Value) {
	case "string":
		return "string"
	case "integer", "number":
		return "0"
	case "boolean":
		return "false"
	}
	return ""
}

// schemaType returns the primary JSON type of a schema.
func schemaType(s *openapi3.Schema) string {
	if s == nil || s.Type == nil {
		return ""
	}
	for _, candidate := range []string{"object", "array", "string", "integer", "number", "boolean"} {
		if s.Type.Includes(candidate) {
			return candidate
		}
	}
	return ""
}

// buildJSONExample produces a JSON object skeleton from a schema, resolving
// $refs greedily and recursing into object properties with a depth cap.
func buildJSONExample(ref *openapi3.SchemaRef) string {
	if ref == nil {
		return "{}"
	}
	v := buildExampleValue(ref, 0)
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return "{}"
	}
	return string(b)
}

func buildExampleValue(ref *openapi3.SchemaRef, depth int) any {
	if ref == nil || ref.Value == nil || depth > 6 {
		return nil
	}
	s := ref.Value
	if s.Example != nil {
		return s.Example
	}
	switch schemaType(s) {
	case "object":
		obj := map[string]any{}
		names := make([]string, 0, len(s.Properties))
		for k := range s.Properties {
			names = append(names, k)
		}
		sort.Strings(names)
		for _, k := range names {
			obj[k] = buildExampleValue(s.Properties[k], depth+1)
		}
		return obj
	case "array":
		if s.Items != nil {
			return []any{buildExampleValue(s.Items, depth+1)}
		}
		return []any{}
	case "string":
		return "string"
	case "integer", "number":
		return 0
	case "boolean":
		return false
	}
	return nil
}

func nowNano() int64 {
	return time.Now().UnixNano()
}
