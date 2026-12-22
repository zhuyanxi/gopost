// Package engine executes requests over HTTP, WebSocket, gRPC and MCP.
// Every protocol returns a normalized model.Response so the UI can render
// results uniformly.
package engine

import (
	"fmt"
	"strings"
	"time"

	"github.com/gopost/gopost/internal/model"
)

// Engine dispatches a request to the executor for its protocol.
type Engine struct{}

// Execute runs the request and returns a normalized response.
func (e *Engine) Execute(req *model.Request, vars []model.KeyValue) (*model.Response, error) {
	start := time.Now()
	var resp *model.Response
	var err error
	switch req.Protocol {
	case model.ProtocolHTTP:
		resp, err = executeHTTP(req, vars)
	case model.ProtocolWebSocket:
		resp, err = executeWebSocket(req, vars)
	case model.ProtocolGRPC:
		resp, err = executeGRPC(req, vars)
	case model.ProtocolMCP:
		resp, err = executeMCP(req, vars)
	default:
		return nil, fmt.Errorf("unsupported protocol %q", req.Protocol)
	}
	if resp == nil {
		resp = &model.Response{Protocol: req.Protocol}
	}
	resp.Duration = time.Since(start)
	if err != nil {
		if resp.Error == "" {
			resp.Error = err.Error()
		}
		return resp, err
	}
	resp.Size = len(resp.Body)
	return resp, nil
}

// interpolate replaces {{var}} placeholders with values from vars.
func interpolate(s string, vars []model.KeyValue) string {
	if s == "" || len(vars) == 0 {
		return s
	}
	for _, v := range vars {
		if !v.Enabled || v.Key == "" {
			continue
		}
		s = strings.ReplaceAll(s, "{{"+v.Key+"}}", v.Value)
	}
	return s
}

// enabledPairs filters out disabled key/value pairs and interpolates values.
func enabledPairs(pairs []model.KeyValue, vars []model.KeyValue) []model.KeyValue {
	out := make([]model.KeyValue, 0, len(pairs))
	for _, p := range pairs {
		if !p.Enabled && p.Key != "" {
			continue
		}
		out = append(out, model.KeyValue{
			Key:     interpolate(p.Key, vars),
			Value:   interpolate(p.Value, vars),
			Enabled: true,
		})
	}
	return out
}
