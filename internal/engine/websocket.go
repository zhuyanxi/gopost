package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/gopost/gopost/internal/model"
	"github.com/gorilla/websocket"
)

const (
	wsReadTimeout  = 15 * time.Second
	wsMaxMessages  = 20
	wsMaxBodyBytes = 512 * 1024
)

func executeWebSocket(req *model.Request, vars []model.KeyValue) (*model.Response, error) {
	cfg := req.WebSocket
	if cfg == nil {
		return nil, fmt.Errorf("websocket request body is nil")
	}
	u := interpolate(cfg.URL, vars)
	if u == "" {
		return nil, fmt.Errorf("websocket url is empty")
	}

	dialer := websocket.Dialer{
		HandshakeTimeout: 10 * time.Second,
	}
	header := http.Header{}
	for _, p := range enabledPairs(cfg.Headers, vars) {
		if p.Key != "" {
			header.Add(p.Key, p.Value)
		}
	}
	conn, resp, err := dialer.DialContext(context.Background(), u, header)
	if err != nil {
		if resp != nil {
			return &model.Response{
				Status: resp.StatusCode, StatusText: resp.Status,
				Protocol: model.ProtocolWebSocket, Error: err.Error(),
			}, err
		}
		return nil, err
	}
	defer conn.Close()

	handshakeHeaders := []model.KeyValue{}
	handshakeStatus := 101
	handshakeText := "101 Switching Protocols"
	if resp != nil {
		handshakeStatus = resp.StatusCode
		handshakeText = resp.Status
		keys := make([]string, 0, len(resp.Header))
		for k := range resp.Header {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			for _, v := range resp.Header[k] {
				handshakeHeaders = append(handshakeHeaders, model.KeyValue{Key: k, Value: v, Enabled: true})
			}
		}
	}

	var lines []string
	initial := interpolate(cfg.InitialMessage, vars)
	if initial != "" {
		if err := conn.WriteMessage(websocket.TextMessage, []byte(initial)); err != nil {
			return nil, fmt.Errorf("send initial message: %w", err)
		}
		lines = append(lines, ">>> "+initial)
	}

	// Collect a few inbound frames, stopping after a quiet period or frame cap.
	var mu sync.Mutex
	mu.Lock()
	collected := readFrames(conn, wsMaxMessages, wsReadTimeout)
	mu.Unlock()
	for _, frame := range collected {
		lines = append(lines, "<<< "+frame)
	}

	body := strings.Join(lines, "\n")
	return &model.Response{
		Status:     handshakeStatus,
		StatusText: handshakeText,
		Headers:    handshakeHeaders,
		Body:       body,
		Protocol:   model.ProtocolWebSocket,
		Meta: map[string]string{
			"url":      u,
			"messages": jsonLineCount(collected),
		},
	}, nil
}

func readFrames(conn *websocket.Conn, max int, quiet time.Duration) []string {
	out := make([]string, 0, max)
	for len(out) < max {
		_ = conn.SetReadDeadline(time.Now().Add(quiet))
		_, msg, err := conn.ReadMessage()
		if err != nil {
			break
		}
		if len(msg) > wsMaxBodyBytes {
			msg = msg[:wsMaxBodyBytes]
		}
		out = append(out, string(msg))
	}
	return out
}

func jsonLineCount(items []string) string {
	return json.Number(fmt.Sprintf("%d", len(items))).String()
}
