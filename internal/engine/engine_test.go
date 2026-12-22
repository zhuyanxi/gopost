package engine

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gopost/gopost/internal/model"
)

func TestHTTPEngine(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("q") != "hello" {
			t.Errorf("missing query: %v", r.URL.Query())
		}
		if got := r.Header.Get("X-Token"); got != "secret" {
			t.Errorf("header X-Token = %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	req := model.NewRequest("c1", model.ProtocolHTTP)
	req.HTTP.Method = "GET"
	req.HTTP.URL = srv.URL + "/api"
	req.HTTP.Query = []model.KeyValue{{Key: "q", Value: "{{term}}", Enabled: true}}
	req.HTTP.Headers = []model.KeyValue{{Key: "X-Token", Value: "{{token}}", Enabled: true}}

	e := &Engine{}
	resp, err := e.Execute(req, []model.KeyValue{{Key: "term", Value: "hello", Enabled: true}, {Key: "token", Value: "secret", Enabled: true}})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if resp.Status != http.StatusCreated {
		t.Fatalf("status = %d", resp.Status)
	}
	if !strings.Contains(resp.Body, `"ok":true`) {
		t.Fatalf("body = %q", resp.Body)
	}
	if resp.Duration <= 0 {
		t.Fatalf("duration not measured")
	}
}

func TestEngineUnsupportedProtocol(t *testing.T) {
	e := &Engine{}
	_, err := e.Execute(&model.Request{Protocol: "bogus"}, nil)
	if err == nil {
		t.Fatal("expected error for unsupported protocol")
	}
}
