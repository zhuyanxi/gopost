// Package model defines the core domain types shared by the engines,
// persistence layer and UI of GoPost.
package model

import (
	"encoding/json"
	"time"
)

// Protocol identifies the wire protocol a request speaks.
type Protocol string

const (
	ProtocolHTTP      Protocol = "http"
	ProtocolWebSocket Protocol = "websocket"
	ProtocolGRPC      Protocol = "grpc"
	ProtocolMCP       Protocol = "mcp"
)

// AllProtocols lists every supported protocol in display order.
var AllProtocols = []Protocol{ProtocolHTTP, ProtocolWebSocket, ProtocolGRPC, ProtocolMCP}

// HTTPMethod is a standard HTTP verb.
type HTTPMethod string

// KeyValue is a reusable header / query / metadata pair.
type KeyValue struct {
	Key   string `json:"key"`
	Value string `json:"value"`
	// Enabled lets the UI disable a pair without deleting it.
	Enabled bool `json:"enabled"`
}

// BodyKind describes how the request body should be interpreted.
type BodyKind string

const (
	BodyNone    BodyKind = "none"
	BodyJSON    BodyKind = "json"
	BodyText    BodyKind = "text"
	BodyForm    BodyKind = "form"
	BodyGraphQL BodyKind = "graphql"
)

// Request is a saved API request of any protocol. Protocol-specific fields
// live in dedicated structs to keep the wire engines strongly typed.
type Request struct {
	ID           string    `json:"id"`
	CollectionID string    `json:"collection_id"`
	Name         string    `json:"name"`
	Protocol     Protocol  `json:"protocol"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`

	HTTP      *HTTPRequest      `json:"http,omitempty"`
	WebSocket *WebSocketRequest `json:"websocket,omitempty"`
	GRPC      *GRPCRequest      `json:"grpc,omitempty"`
	MCP       *MCPRequest       `json:"mcp,omitempty"`
}

// HTTPRequest holds the inputs for an HTTP call.
type HTTPRequest struct {
	Method   HTTPMethod `json:"method"`
	URL      string     `json:"url"`
	Headers  []KeyValue `json:"headers"`
	Query    []KeyValue `json:"query"`
	BodyKind BodyKind   `json:"body_kind"`
	Body     string     `json:"body"`
	// TimeoutSeconds is the per-request deadline; 0 uses the engine default.
	TimeoutSeconds int `json:"timeout_seconds"`
}

// WebSocketRequest holds handshake URL, headers and an initial message.
type WebSocketRequest struct {
	URL            string     `json:"url"`
	Headers        []KeyValue `json:"headers"`
	InitialMessage string     `json:"initial_message"`
}

// GRPCRequest holds server reflection details and the JSON payload.
type GRPCRequest struct {
	Target    string     `json:"target"`
	Service   string     `json:"service"`
	Method    string     `json:"method"`
	Metadata  []KeyValue `json:"metadata"`
	JSONBody  string     `json:"json_body"`
	Plaintext bool       `json:"plaintext"`
	// ProtoPaths and ProtoFiles support reflection-less invocation.
	ProtoPaths     []string `json:"proto_paths"`
	ProtoFiles     []string `json:"proto_files"`
	TimeoutSeconds int      `json:"timeout_seconds"`
}

// MCPTransport selects how the MCP client reaches the server.
type MCPTransport string

const (
	MCPStdio          MCPTransport = "stdio"
	MCPStreamableHTTP MCPTransport = "streamable_http"
)

// MCPRequest holds MCP connection details and the JSON-RPC method call.
type MCPRequest struct {
	Transport MCPTransport `json:"transport"`
	// Command is the stdio server executable (stdio transport).
	Command string     `json:"command"`
	Args    []string   `json:"args"`
	Env     []KeyValue `json:"env"`
	// URL is the endpoint for the Streamable HTTP transport.
	URL     string     `json:"url"`
	Headers []KeyValue `json:"headers"`
	// Method is the JSON-RPC method, e.g. "tools/list" or "tools/call".
	Method string `json:"method"`
	// Params is the raw JSON object passed as the JSON-RPC params field.
	Params string `json:"params"`
}

// Collection groups related requests, mirroring a Postman collection.
type Collection struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Source      string    `json:"source"` // "manual" or an importer name
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// Response is the normalized result of executing any protocol request.
type Response struct {
	Status     int               `json:"status"`
	StatusText string            `json:"status_text"`
	Headers    []KeyValue        `json:"headers"`
	Body       string            `json:"body"`
	Duration   time.Duration     `json:"duration"`
	Size       int               `json:"size"`
	Protocol   Protocol          `json:"protocol"`
	Error      string            `json:"error"`
	Meta       map[string]string `json:"meta"`
}

// HistoryEntry records a single execution of a request.
type HistoryEntry struct {
	ID        string        `json:"id"`
	RequestID string        `json:"request_id"`
	Name      string        `json:"name"`
	Protocol  Protocol      `json:"protocol"`
	Status    int           `json:"status"`
	Duration  time.Duration `json:"duration"`
	CreatedAt time.Time     `json:"created_at"`
	Snapshot  string        `json:"snapshot"` // serialized request at execution time
}

// Environment is a named set of variables usable in request templates.
type Environment struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Variables []KeyValue `json:"variables"`
	UpdatedAt time.Time  `json:"updated_at"`
}

// NewRequest builds a request with sensible defaults for the protocol.
func NewRequest(collectionID string, p Protocol) *Request {
	now := time.Now().UTC()
	r := &Request{
		ID:           newID(),
		CollectionID: collectionID,
		Name:         "Untitled " + string(p),
		Protocol:     p,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	switch p {
	case ProtocolHTTP:
		r.HTTP = &HTTPRequest{Method: "GET", URL: "https://", Headers: []KeyValue{}, Query: []KeyValue{}, BodyKind: BodyNone}
	case ProtocolWebSocket:
		r.WebSocket = &WebSocketRequest{URL: "wss://", Headers: []KeyValue{}}
	case ProtocolGRPC:
		r.GRPC = &GRPCRequest{Target: "", JSONBody: "{}", Plaintext: true, Metadata: []KeyValue{}}
	case ProtocolMCP:
		r.MCP = &MCPRequest{Transport: MCPStdio, Method: "tools/list", Params: "{}", Env: []KeyValue{}, Headers: []KeyValue{}}
	}
	return r
}

// newID returns a time-sortable unique identifier without external deps.
func newID() string {
	return time.Now().UTC().Format("20060102150405.000000000")
}

// ToJSON serializes any domain value to an indented JSON string.
func ToJSON(v any) string {
	b, _ := json.MarshalIndent(v, "", "  ")
	return string(b)
}
