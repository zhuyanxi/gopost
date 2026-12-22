package engine

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"time"

	"github.com/gopost/gopost/internal/model"
)

const defaultHTTPTimeout = 30 * time.Second

func executeHTTP(req *model.Request, vars []model.KeyValue) (*model.Response, error) {
	cfg := req.HTTP
	if cfg == nil {
		return nil, fmt.Errorf("http request body is nil")
	}
	method := string(cfg.Method)
	if method == "" {
		method = http.MethodGet
	}

	// Build URL with query parameters.
	rawURL := interpolate(cfg.URL, vars)
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("parse url: %w", err)
	}
	q := u.Query()
	for _, p := range enabledPairs(cfg.Query, vars) {
		if p.Key != "" {
			q.Add(p.Key, p.Value)
		}
	}
	u.RawQuery = q.Encode()

	body := interpolate(cfg.Body, vars)
	var bodyReader io.Reader
	if cfg.BodyKind != model.BodyNone && body != "" {
		bodyReader = bytes.NewBufferString(body)
	}
	ctx := context.Background()
	timeout := defaultHTTPTimeout
	if cfg.TimeoutSeconds > 0 {
		timeout = time.Duration(cfg.TimeoutSeconds) * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	httpReq, err := http.NewRequestWithContext(ctx, method, u.String(), bodyReader)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	for _, p := range enabledPairs(cfg.Headers, vars) {
		if p.Key != "" {
			httpReq.Header.Add(p.Key, p.Value)
		}
	}
	if cfg.BodyKind == model.BodyJSON && httpReq.Header.Get("Content-Type") == "" {
		httpReq.Header.Set("Content-Type", "application/json")
	}

	client := &http.Client{Timeout: timeout}
	resp, err := client.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read body: %w", err)
	}

	headers := make([]model.KeyValue, 0, len(resp.Header))
	for k, values := range resp.Header {
		for _, v := range values {
			headers = append(headers, model.KeyValue{Key: k, Value: v, Enabled: true})
		}
	}
	sort.Slice(headers, func(i, j int) bool { return headers[i].Key < headers[j].Key })

	return &model.Response{
		Status:     resp.StatusCode,
		StatusText: resp.Status,
		Headers:    headers,
		Body:       string(respBody),
		Protocol:   model.ProtocolHTTP,
		Meta: map[string]string{
			"url":    u.String(),
			"method": method,
			"proto":  resp.Proto,
		},
	}, nil
}
