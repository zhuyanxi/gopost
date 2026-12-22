// Package store persists collections, requests, history and environments in
// a local SQLite database through the MyGo SQLite plugin.
package store

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
	"github.com/gopost/gopost/internal/model"
)

// Store owns the SQLite connection and exposes typed CRUD helpers.
type Store struct {
	db *sqlite.DB
}

// Open opens (or creates) the database at dir/gopost.db and initializes schema.
func Open(dir string) (*Store, error) {
	if err := sqlite.Load(); err != nil {
		return nil, fmt.Errorf("load sqlite: %w", err)
	}
	db, err := sqlite.Open(context.Background(), filepath.Join(dir, "gopost.db"), sqlite.OpenOptions{})
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	s := &Store{db: db}
	if err := s.initSchema(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// Close closes the underlying database.
func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) initSchema() error {
	ctx := context.Background()
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS collections (
			id TEXT PRIMARY KEY, name TEXT NOT NULL, description TEXT,
			source TEXT, created_at TEXT, updated_at TEXT)`,
		`CREATE TABLE IF NOT EXISTS requests (
			id TEXT PRIMARY KEY, collection_id TEXT NOT NULL, name TEXT NOT NULL,
			protocol TEXT NOT NULL, payload TEXT NOT NULL, created_at TEXT, updated_at TEXT)`,
		`CREATE INDEX IF NOT EXISTS idx_requests_collection ON requests(collection_id)`,
		`CREATE TABLE IF NOT EXISTS history (
			id TEXT PRIMARY KEY, request_id TEXT, name TEXT, protocol TEXT,
			status INTEGER, duration_ns INTEGER, created_at TEXT, snapshot TEXT)`,
		`CREATE INDEX IF NOT EXISTS idx_history_created ON history(created_at)`,
		`CREATE TABLE IF NOT EXISTS environments (
			id TEXT PRIMARY KEY, name TEXT NOT NULL, variables TEXT, updated_at TEXT)`,
	}
	for _, sql := range stmts {
		if _, err := s.db.Execute(ctx, sql); err != nil {
			return fmt.Errorf("init schema: %w", err)
		}
	}
	return nil
}

// ---- helpers -------------------------------------------------------------

func str(v any) string {
	if v == nil {
		return ""
	}
	if x, ok := v.(string); ok {
		return x
	}
	return fmt.Sprint(v)
}

func i64(v any) int64 {
	if x, ok := v.(int64); ok {
		return x
	}
	return 0
}

func parseTime(v any) time.Time {
	t, err := time.Parse(time.RFC3339Nano, str(v))
	if err != nil {
		return time.Time{}
	}
	return t
}

// ---- collections ---------------------------------------------------------

// CreateCollection inserts a collection.
func (s *Store) CreateCollection(c *model.Collection) error {
	if c.CreatedAt.IsZero() {
		c.CreatedAt = time.Now().UTC()
	}
	if c.UpdatedAt.IsZero() {
		c.UpdatedAt = c.CreatedAt
	}
	_, err := s.db.Execute(context.Background(),
		`INSERT INTO collections(id,name,description,source,created_at,updated_at) VALUES(?,?,?,?,?,?)`,
		c.ID, c.Name, c.Description, c.Source,
		c.CreatedAt.Format(time.RFC3339Nano), c.UpdatedAt.Format(time.RFC3339Nano))
	return err
}

// UpdateCollection saves changes to an existing collection.
func (s *Store) UpdateCollection(c *model.Collection) error {
	c.UpdatedAt = time.Now().UTC()
	_, err := s.db.Execute(context.Background(),
		`UPDATE collections SET name=?,description=?,source=?,updated_at=? WHERE id=?`,
		c.Name, c.Description, c.Source, c.UpdatedAt.Format(time.RFC3339Nano), c.ID)
	return err
}

// DeleteCollection removes a collection and all of its requests.
func (s *Store) DeleteCollection(id string) error {
	ctx := context.Background()
	_, err := s.db.Transaction(ctx, []sqlite.Statement{
		{SQL: `DELETE FROM requests WHERE collection_id=?`, Args: []any{id}},
		{SQL: `DELETE FROM collections WHERE id=?`, Args: []any{id}},
	})
	return err
}

// Collection retrieves one collection by id.
func (s *Store) Collection(id string) (*model.Collection, error) {
	rows, err := s.db.Query(context.Background(),
		`SELECT id,name,description,source,created_at,updated_at FROM collections WHERE id=?`, id)
	if err != nil {
		return nil, err
	}
	if len(rows.Values) == 0 {
		return nil, fmt.Errorf("collection %q not found", id)
	}
	r := rows.Values[0]
	return &model.Collection{
		ID: str(r[0]), Name: str(r[1]), Description: str(r[2]), Source: str(r[3]),
		CreatedAt: parseTime(r[4]), UpdatedAt: parseTime(r[5]),
	}, nil
}

// Collections returns all collections ordered by name.
func (s *Store) Collections() ([]model.Collection, error) {
	rows, err := s.db.Query(context.Background(),
		`SELECT id,name,description,source,created_at,updated_at FROM collections ORDER BY name`)
	if err != nil {
		return nil, err
	}
	out := make([]model.Collection, 0, len(rows.Values))
	for _, r := range rows.Values {
		out = append(out, model.Collection{
			ID: str(r[0]), Name: str(r[1]), Description: str(r[2]), Source: str(r[3]),
			CreatedAt: parseTime(r[4]), UpdatedAt: parseTime(r[5]),
		})
	}
	return out, nil
}

// ---- requests ------------------------------------------------------------

func marshalRequest(r *model.Request) (string, error) {
	b, err := json.Marshal(r)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func unmarshalRequest(payload string) (*model.Request, error) {
	var r model.Request
	if err := json.Unmarshal([]byte(payload), &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// SaveRequest inserts or updates a request.
func (s *Store) SaveRequest(r *model.Request) error {
	r.UpdatedAt = time.Now().UTC()
	if r.CreatedAt.IsZero() {
		r.CreatedAt = r.UpdatedAt
	}
	if r.ID == "" {
		r.ID = fmt.Sprintf("req_%d", time.Now().UnixNano())
	}
	payload, err := marshalRequest(r)
	if err != nil {
		return err
	}
	_, err = s.db.Execute(context.Background(),
		`INSERT INTO requests(id,collection_id,name,protocol,payload,created_at,updated_at)
		 VALUES(?,?,?,?,?,?,?)
		 ON CONFLICT(id) DO UPDATE SET name=excluded.name, protocol=excluded.protocol,
		 payload=excluded.payload, updated_at=excluded.updated_at`,
		r.ID, r.CollectionID, r.Name, string(r.Protocol), payload,
		r.CreatedAt.Format(time.RFC3339Nano), r.UpdatedAt.Format(time.RFC3339Nano))
	return err
}

// DeleteRequest removes a request by id.
func (s *Store) DeleteRequest(id string) error {
	_, err := s.db.Execute(context.Background(), `DELETE FROM requests WHERE id=?`, id)
	return err
}

// Request retrieves one request by id.
func (s *Store) Request(id string) (*model.Request, error) {
	rows, err := s.db.Query(context.Background(), `SELECT payload FROM requests WHERE id=?`, id)
	if err != nil {
		return nil, err
	}
	if len(rows.Values) == 0 {
		return nil, fmt.Errorf("request %q not found", id)
	}
	return unmarshalRequest(str(rows.Values[0][0]))
}

// Requests returns all requests in a collection.
func (s *Store) Requests(collectionID string) ([]model.Request, error) {
	rows, err := s.db.Query(context.Background(),
		`SELECT payload FROM requests WHERE collection_id=? ORDER BY name`, collectionID)
	if err != nil {
		return nil, err
	}
	out := make([]model.Request, 0, len(rows.Values))
	for _, row := range rows.Values {
		r, err := unmarshalRequest(str(row[0]))
		if err != nil {
			continue
		}
		out = append(out, *r)
	}
	return out, nil
}

// AllRequests returns every request, across all collections.
func (s *Store) AllRequests() ([]model.Request, error) {
	rows, err := s.db.Query(context.Background(), `SELECT payload FROM requests ORDER BY name`)
	if err != nil {
		return nil, err
	}
	out := make([]model.Request, 0, len(rows.Values))
	for _, row := range rows.Values {
		r, err := unmarshalRequest(str(row[0]))
		if err != nil {
			continue
		}
		out = append(out, *r)
	}
	return out, nil
}

// ---- history -------------------------------------------------------------

// AddHistory records an execution result.
func (s *Store) AddHistory(e *model.HistoryEntry) error {
	if e.ID == "" {
		e.ID = fmt.Sprintf("his_%d", time.Now().UnixNano())
	}
	if e.CreatedAt.IsZero() {
		e.CreatedAt = time.Now().UTC()
	}
	_, err := s.db.Execute(context.Background(),
		`INSERT INTO history(id,request_id,name,protocol,status,duration_ns,created_at,snapshot)
		 VALUES(?,?,?,?,?,?,?,?)`,
		e.ID, e.RequestID, e.Name, string(e.Protocol), e.Status,
		int64(e.Duration), e.CreatedAt.Format(time.RFC3339Nano), e.Snapshot)
	return err
}

// History returns the most recent entries.
func (s *Store) History(limit int) ([]model.HistoryEntry, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.db.Query(context.Background(),
		`SELECT id,request_id,name,protocol,status,duration_ns,created_at,snapshot
		 FROM history ORDER BY created_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	out := make([]model.HistoryEntry, 0, len(rows.Values))
	for _, r := range rows.Values {
		out = append(out, model.HistoryEntry{
			ID: str(r[0]), RequestID: str(r[1]), Name: str(r[2]),
			Protocol: model.Protocol(str(r[3])), Status: int(i64(r[4])),
			Duration: time.Duration(i64(r[5])), CreatedAt: parseTime(r[6]), Snapshot: str(r[7]),
		})
	}
	return out, nil
}

// ClearHistory deletes all history entries.
func (s *Store) ClearHistory() error {
	_, err := s.db.Execute(context.Background(), `DELETE FROM history`)
	return err
}

// ---- environments --------------------------------------------------------

// SaveEnvironment inserts or updates an environment.
func (s *Store) SaveEnvironment(e *model.Environment) error {
	if e.ID == "" {
		e.ID = fmt.Sprintf("env_%d", time.Now().UnixNano())
	}
	e.UpdatedAt = time.Now().UTC()
	vars, err := json.Marshal(e.Variables)
	if err != nil {
		return err
	}
	_, err = s.db.Execute(context.Background(),
		`INSERT INTO environments(id,name,variables,updated_at) VALUES(?,?,?,?)
		 ON CONFLICT(id) DO UPDATE SET name=excluded.name, variables=excluded.variables,
		 updated_at=excluded.updated_at`,
		e.ID, e.Name, string(vars), e.UpdatedAt.Format(time.RFC3339Nano))
	return err
}

// Environments returns all environments.
func (s *Store) Environments() ([]model.Environment, error) {
	rows, err := s.db.Query(context.Background(),
		`SELECT id,name,variables,updated_at FROM environments ORDER BY name`)
	if err != nil {
		return nil, err
	}
	out := make([]model.Environment, 0, len(rows.Values))
	for _, r := range rows.Values {
		var vars []model.KeyValue
		_ = json.Unmarshal([]byte(str(r[2])), &vars)
		out = append(out, model.Environment{
			ID: str(r[0]), Name: str(r[1]), Variables: vars, UpdatedAt: parseTime(r[3]),
		})
	}
	return out, nil
}

// DeleteEnvironment removes an environment by id.
func (s *Store) DeleteEnvironment(id string) error {
	_, err := s.db.Execute(context.Background(), `DELETE FROM environments WHERE id=?`, id)
	return err
}
