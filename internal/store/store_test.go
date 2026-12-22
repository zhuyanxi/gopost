package store

import (
	"path/filepath"
	"testing"

	"github.com/gopost/gopost/internal/model"
)

func TestStoreCRUD(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer s.Close()

	// Collection.
	c := &model.Collection{ID: "c1", Name: "Sample API", Source: "manual"}
	if err := s.CreateCollection(c); err != nil {
		t.Fatalf("create collection: %v", err)
	}
	cols, err := s.Collections()
	if err != nil || len(cols) != 1 || cols[0].Name != "Sample API" {
		t.Fatalf("collections: %v %+v", err, cols)
	}

	// Request.
	r := model.NewRequest("c1", model.ProtocolHTTP)
	r.Name = "Get users"
	r.HTTP.URL = "https://api.example.com/users"
	if err := s.SaveRequest(r); err != nil {
		t.Fatalf("save request: %v", err)
	}
	got, err := s.Request(r.ID)
	if err != nil || got.HTTP.URL != "https://api.example.com/users" {
		t.Fatalf("request: %v %+v", err, got)
	}
	reqs, err := s.Requests("c1")
	if err != nil || len(reqs) != 1 {
		t.Fatalf("requests: %v %+v", err, reqs)
	}

	// History.
	if err := s.AddHistory(&model.HistoryEntry{RequestID: r.ID, Name: r.Name, Protocol: r.Protocol, Status: 200}); err != nil {
		t.Fatalf("add history: %v", err)
	}
	h, err := s.History(10)
	if err != nil || len(h) != 1 || h[0].Status != 200 {
		t.Fatalf("history: %v %+v", err, h)
	}

	// Environment.
	env := &model.Environment{Name: "Dev", Variables: []model.KeyValue{{Key: "base", Value: "https://dev", Enabled: true}}}
	if err := s.SaveEnvironment(env); err != nil {
		t.Fatalf("save env: %v", err)
	}
	envs, err := s.Environments()
	if err != nil || len(envs) != 1 || envs[0].Name != "Dev" {
		t.Fatalf("envs: %v %+v", err, envs)
	}

	// Verify the database file was created in the requested dir.
	if _, err := filepath.Glob(filepath.Join(dir, "gopost.db")); err != nil {
		t.Fatal(err)
	}
}
