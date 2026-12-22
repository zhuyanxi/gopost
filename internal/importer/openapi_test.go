package importer

import (
	"testing"

	"github.com/gopost/gopost/internal/model"
	"github.com/gopost/gopost/internal/store"
)

const openapi3Spec = `
openapi: 3.0.0
info:
  title: Pet Store
  version: 1.0.0
servers:
  - url: https://api.petstore.example/v1
paths:
  /pets/{petId}:
    get:
      operationId: getPet
      parameters:
        - name: petId
          in: path
          required: true
          schema:
            type: string
        - name: verbose
          in: query
          schema:
            type: boolean
      responses:
        '200':
          description: ok
    post:
      operationId: createPet
      requestBody:
        content:
          application/json:
            schema:
              type: object
              properties:
                name:
                  type: string
                age:
                  type: integer
      responses:
        '201':
          description: created
`

const swagger2Spec = `
swagger: "2.0"
info:
  title: Legacy API
  version: 1.0.0
host: legacy.example.com
basePath: /api
schemes:
  - https
paths:
  /users:
    get:
      operationId: listUsers
      responses:
        '200':
          description: ok
`

func runImport(t *testing.T, spec, name string) *Result {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	res, err := Import(st, []byte(spec), name)
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	return res
}

func TestImportOpenAPI3(t *testing.T) {
	res := runImport(t, openapi3Spec, "")
	if res.Collection.Name != "Pet Store" {
		t.Fatalf("collection name = %q", res.Collection.Name)
	}
	if len(res.Requests) != 2 {
		t.Fatalf("requests = %d, want 2", len(res.Requests))
	}
	var get model.Request
	for _, r := range res.Requests {
		if r.Name == "getPet" {
			get = r
		}
	}
	if get.HTTP == nil || get.HTTP.Method != "GET" {
		t.Fatalf("get request invalid: %+v", get.HTTP)
	}
	if get.HTTP.URL != "https://api.petstore.example/v1/pets/string" {
		t.Fatalf("url = %q", get.HTTP.URL)
	}
	if len(get.HTTP.Query) != 1 || get.HTTP.Query[0].Key != "verbose" {
		t.Fatalf("query = %+v", get.HTTP.Query)
	}
}

func TestImportSwagger2(t *testing.T) {
	res := runImport(t, swagger2Spec, "")
	if len(res.Requests) != 1 {
		t.Fatalf("requests = %d, want 1", len(res.Requests))
	}
	r := res.Requests[0]
	if r.HTTP.Method != "GET" {
		t.Fatalf("method = %q", r.HTTP.Method)
	}
	if !contains(r.HTTP.URL, "legacy.example.com") {
		t.Fatalf("url = %q", r.HTTP.URL)
	}
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || len(sub) == 0 || indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
