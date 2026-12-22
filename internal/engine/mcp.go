package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/gopost/gopost/internal/model"
	"github.com/mark3labs/mcp-go/client"
	"github.com/mark3labs/mcp-go/client/transport"
	"github.com/mark3labs/mcp-go/mcp"
)

const defaultMCPTimeout = 30 * time.Second

func executeMCP(req *model.Request, vars []model.KeyValue) (*model.Response, error) {
	cfg := req.MCP
	if cfg == nil {
		return nil, fmt.Errorf("mcp request body is nil")
	}

	ctx, cancel := context.WithTimeout(context.Background(), defaultMCPTimeout)
	defer cancel()

	var c *client.Client
	var err error
	switch cfg.Transport {
	case model.MCPStdio:
		if strings.TrimSpace(cfg.Command) == "" {
			return nil, fmt.Errorf("mcp stdio command is empty")
		}
		env := []string{}
		for _, p := range enabledPairs(cfg.Env, vars) {
			env = append(env, p.Key+"="+p.Value)
		}
		args := make([]string, 0, len(cfg.Args))
		for _, a := range cfg.Args {
			args = append(args, interpolate(a, vars))
		}
		c, err = client.NewStdioMCPClient(interpolate(cfg.Command, vars), env, args...)
	case model.MCPStreamableHTTP:
		if strings.TrimSpace(cfg.URL) == "" {
			return nil, fmt.Errorf("mcp streamable http url is empty")
		}
		headerMap := map[string]string{}
		for _, p := range enabledPairs(cfg.Headers, vars) {
			if p.Key != "" {
				headerMap[p.Key] = p.Value
			}
		}
		opts := []transport.StreamableHTTPCOption{transport.WithHTTPTimeout(defaultMCPTimeout)}
		if len(headerMap) > 0 {
			opts = append(opts, transport.WithHTTPHeaders(headerMap))
		}
		c, err = client.NewStreamableHttpClient(interpolate(cfg.URL, vars), opts...)
	default:
		return nil, fmt.Errorf("unsupported mcp transport %q", cfg.Transport)
	}
	if err != nil {
		return nil, fmt.Errorf("create mcp client: %w", err)
	}
	defer c.Close()

	initResp, err := c.Initialize(ctx, mcp.InitializeRequest{
		Params: mcp.InitializeParams{
			ProtocolVersion: mcp.LATEST_PROTOCOL_VERSION,
			ClientInfo:      mcp.Implementation{Name: "GoPost", Version: "0.1.0"},
			Capabilities:    mcp.ClientCapabilities{},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("mcp initialize: %w", err)
	}

	method := strings.TrimSpace(cfg.Method)
	if method == "" {
		method = "tools/list"
	}
	params := strings.TrimSpace(interpolate(cfg.Params, vars))
	if params == "" {
		params = "{}"
	}
	var args map[string]any
	if err := json.Unmarshal([]byte(params), &args); err != nil {
		return nil, fmt.Errorf("mcp params must be a JSON object: %w", err)
	}

	body, meta, err := callMCPMethod(ctx, c, method, args)
	resp := &model.Response{
		StatusText: "OK",
		Body:       body,
		Protocol:   model.ProtocolMCP,
		Meta: map[string]string{
			"transport":        string(cfg.Transport),
			"method":           method,
			"server":           initResp.ServerInfo.Name + " " + initResp.ServerInfo.Version,
			"protocol_version": initResp.ProtocolVersion,
		},
	}
	for k, v := range meta {
		resp.Meta[k] = v
	}
	if err != nil {
		resp.StatusText = "ERROR"
		resp.Error = err.Error()
		return resp, err
	}
	resp.Status = 200
	return resp, nil
}

func callMCPMethod(ctx context.Context, c *client.Client, method string, args map[string]any) (string, map[string]string, error) {
	meta := map[string]string{}
	switch method {
	case "initialize":
		b, _ := json.MarshalIndent(args, "", "  ")
		return string(b), meta, nil
	case "tools/list":
		res, err := c.ListTools(ctx, mcp.ListToolsRequest{})
		if err != nil {
			return "", meta, err
		}
		meta["count"] = fmt.Sprintf("%d", len(res.Tools))
		return toJSON(res), meta, nil
	case "tools/call":
		name, _ := args["name"].(string)
		if name == "" {
			return "", meta, fmt.Errorf("tools/call requires 'name' in params")
		}
		res, err := c.CallTool(ctx, mcp.CallToolRequest{Params: mcp.CallToolParams{
			Name: name, Arguments: args["arguments"],
		}})
		if err != nil {
			return "", meta, err
		}
		if res.IsError {
			meta["tool_error"] = "true"
		}
		return toJSON(res), meta, nil
	case "resources/list":
		res, err := c.ListResources(ctx, mcp.ListResourcesRequest{})
		if err != nil {
			return "", meta, err
		}
		meta["count"] = fmt.Sprintf("%d", len(res.Resources))
		return toJSON(res), meta, nil
	case "prompts/list":
		res, err := c.ListPrompts(ctx, mcp.ListPromptsRequest{})
		if err != nil {
			return "", meta, err
		}
		meta["count"] = fmt.Sprintf("%d", len(res.Prompts))
		return toJSON(res), meta, nil
	case "ping":
		if err := c.Ping(ctx); err != nil {
			return "", meta, err
		}
		return "pong", meta, nil
	default:
		return "", meta, fmt.Errorf("unsupported mcp method %q (use tools/list, tools/call, resources/list, prompts/list, ping)", method)
	}
}

func toJSON(v any) string {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Sprintf("{\"error\":%q}", err.Error())
	}
	return string(b)
}
