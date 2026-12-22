// Seed populates a local database with demo collections, requests,
// history and environments so the UI has meaningful content to display.
package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/gopost/gopost/internal/model"
	"github.com/gopost/gopost/internal/store"
)

func main() {
	home, err := os.UserHomeDir()
	if err != nil {
		log.Fatal(err)
	}
	dir := filepath.Join(home, ".gopost")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		log.Fatal(err)
	}
	st, err := store.Open(dir)
	if err != nil {
		log.Fatal(err)
	}
	defer st.Close()

	// Clear existing demo collections by recreating fresh entries.
	now := time.Now().UTC()

	c1 := &model.Collection{ID: "demo_petstore", Name: "Pet Store API", Description: "OpenAPI 3 sample", Source: "openapi", CreatedAt: now, UpdatedAt: now}
	c2 := &model.Collection{ID: "demo_internal", Name: "Internal Services", Description: "Manually curated", Source: "manual", CreatedAt: now, UpdatedAt: now}
	for _, c := range []*model.Collection{c1, c2} {
		_ = st.DeleteCollection(c.ID)
		if err := st.CreateCollection(c); err != nil {
			log.Fatal(err)
		}
	}

	makeReq := func(id, coll, name string, p model.Protocol) *model.Request {
		r := model.NewRequest(coll, p)
		r.ID = id
		r.Name = name
		return r
	}

	r1 := makeReq("demo_http_1", c1.ID, "List pets", model.ProtocolHTTP)
	r1.HTTP.Method = "GET"
	r1.HTTP.URL = "{{baseUrl}}/pets"
	r1.HTTP.Query = []model.KeyValue{{Key: "limit", Value: "20", Enabled: true}, {Key: "status", Value: "available", Enabled: true}}
	r1.HTTP.Headers = []model.KeyValue{{Key: "Accept", Value: "application/json", Enabled: true}, {Key: "X-Api-Key", Value: "{{apiKey}}", Enabled: true}}

	r2 := makeReq("demo_http_2", c1.ID, "Create pet", model.ProtocolHTTP)
	r2.HTTP.Method = "POST"
	r2.HTTP.URL = "{{baseUrl}}/pets"
	r2.HTTP.Headers = []model.KeyValue{{Key: "Content-Type", Value: "application/json", Enabled: true}}
	r2.HTTP.BodyKind = model.BodyJSON
	r2.HTTP.Body = "{\n  \"name\": \"Fluffy\",\n  \"category\": \"cat\",\n  \"age\": 3\n}"

	r3 := makeReq("demo_ws_1", c2.ID, "Echo socket", model.ProtocolWebSocket)
	r3.WebSocket.URL = "wss://echo.example.com/ws"
	r3.WebSocket.InitialMessage = `{"type":"ping","seq":1}`

	r4 := makeReq("demo_grpc_1", c2.ID, "GetUser", model.ProtocolGRPC)
	r4.GRPC.Target = "localhost:50051"
	r4.GRPC.Service = "user.v1.UserService"
	r4.GRPC.Method = "GetUser"
	r4.GRPC.JSONBody = "{\n  \"user_id\": \"u-1001\"\n}"

	r5 := makeReq("demo_mcp_1", c2.ID, "List MCP tools", model.ProtocolMCP)
	r5.MCP.Method = "tools/list"
	r5.MCP.Params = "{}"

	for _, r := range []*model.Request{r1, r2, r3, r4, r5} {
		if err := st.SaveRequest(r); err != nil {
			log.Fatal(err)
		}
	}

	_ = st.ClearHistory()
	for i, h := range []model.HistoryEntry{
		{RequestID: r1.ID, Name: r1.Name, Protocol: r1.Protocol, Status: 200, Duration: 180 * time.Millisecond},
		{RequestID: r2.ID, Name: r2.Name, Protocol: r2.Protocol, Status: 201, Duration: 245 * time.Millisecond},
		{RequestID: r4.ID, Name: r4.Name, Protocol: r4.Protocol, Status: 0, Duration: 92 * time.Millisecond},
	} {
		h.ID = fmt.Sprintf("demo_hist_%d", i)
		h.CreatedAt = now.Add(-time.Duration(i) * time.Minute)
		if err := st.AddHistory(&h); err != nil {
			log.Fatal(err)
		}
	}

	env := &model.Environment{ID: "demo_env", Name: "Staging", Variables: []model.KeyValue{
		{Key: "baseUrl", Value: "https://staging.api.petstore.example/v1", Enabled: true},
		{Key: "apiKey", Value: "sk-demo-xxxxx", Enabled: true},
	}, UpdatedAt: now}
	_ = st.DeleteEnvironment(env.ID)
	if err := st.SaveEnvironment(env); err != nil {
		log.Fatal(err)
	}

	fmt.Println("seed ok:", dir)
}
