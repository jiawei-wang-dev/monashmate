package fact

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"database/sql/driver"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestMySQLStoreValidateChunksUsesOneQueryAndHydratesFacts(t *testing.T) {
	now := time.Date(2026, 10, 19, 12, 0, 0, 0, time.UTC)
	content := "当前有效制度正文"
	digest := sha256.Sum256([]byte(content))
	state := &validationDriverState{rows: [][]driver.Value{{
		"chunk_1", "doc_1", "version_1", string(DepartmentJWC), int64(0),
		"退课要求", content, []byte(`["退课"]`), nil, nil,
		hex.EncodeToString(digest[:]), int64(len([]rune(content))), []byte(`{"authority":"official"}`), now,
		"doc_1", string(DepartmentJWC), "退课办法", "regulation", "upload", now, now,
		"version_1", "doc_1", "1.0", string(VersionActive), "policy.docx", strings.Repeat("a", 64),
		nil, nil, nil, now, now, now, nil,
	}}}
	db := sql.OpenDB(validationConnector{state: state})
	t.Cleanup(func() { _ = db.Close() })
	store, err := NewMySQLStore(db)
	if err != nil {
		t.Fatalf("NewMySQLStore() error = %v", err)
	}

	validated, err := store.ValidateChunks(context.Background(), []string{"chunk_1", "chunk_missing"}, ValidationScope{
		AllowedDepartments: []DepartmentID{DepartmentJWC},
		AsOf:               now,
	})
	if err != nil {
		t.Fatalf("ValidateChunks() error = %v", err)
	}
	if state.queryCount != 1 {
		t.Fatalf("query count = %d, want 1", state.queryCount)
	}
	value, ok := validated["chunk_1"]
	if !ok || value.Chunk.Content != content || value.Version.Status != VersionActive || value.Document.DepartmentID != DepartmentJWC {
		t.Fatalf("validated = %#v", validated)
	}
	if !strings.Contains(state.query, "JOIN campus_document_versions") || !strings.Contains(state.query, "c.id IN (?,?)") {
		t.Fatalf("query = %q", state.query)
	}
}

func TestMySQLStoreTransactionUsesOneBatchChunkInsertAndCommitsOutboxTogether(t *testing.T) {
	state := &transactionDriverState{}
	db := sql.OpenDB(transactionConnector{state: state})
	t.Cleanup(func() { _ = db.Close() })
	store, err := NewMySQLStore(db)
	if err != nil {
		t.Fatalf("NewMySQLStore() error = %v", err)
	}
	input := pendingInput("doc_sql", "ver_sql", "1.0", DepartmentJWC, "", true)
	second := input.Chunks[0]
	second.ID = "chk_ver_sql_2"
	second.ChunkIndex = 1

	err = store.WithTransaction(context.Background(), func(transaction Transaction) error {
		if err := transaction.InsertChunks(context.Background(), []Chunk{input.Chunks[0], second}); err != nil {
			return err
		}
		return transaction.CreateOutboxEvent(context.Background(), input.Outbox)
	})
	if err != nil {
		t.Fatalf("WithTransaction() error = %v", err)
	}
	state.mu.Lock()
	defer state.mu.Unlock()
	if !state.committed || state.rolledBack || len(state.execQueries) != 2 {
		t.Fatalf("committed=%t rolledBack=%t exec=%d", state.committed, state.rolledBack, len(state.execQueries))
	}
	if strings.Count(state.execQueries[0], "(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)") != 2 {
		t.Fatalf("chunk insert is not one two-row batch: %s", state.execQueries[0])
	}
	if !strings.Contains(state.execQueries[1], "INSERT INTO campus_outbox_events") {
		t.Fatalf("second statement = %s", state.execQueries[1])
	}
}

func TestMySQLStoreCreatesDepartmentWithoutUpsert(t *testing.T) {
	state := &transactionDriverState{}
	db := sql.OpenDB(transactionConnector{state: state})
	t.Cleanup(func() { _ = db.Close() })
	store, err := NewMySQLStore(db)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 10, 20, 12, 0, 0, 0, time.UTC)
	if err := store.CreateDepartment(context.Background(), Department{
		ID: "dept_exchange", Name: "国际交流处", Category: "academic", CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("CreateDepartment() error = %v", err)
	}
	state.mu.Lock()
	defer state.mu.Unlock()
	if len(state.execQueries) != 1 || !strings.Contains(state.execQueries[0], "INSERT INTO campus_departments") ||
		strings.Contains(strings.ToUpper(state.execQueries[0]), "ON DUPLICATE") {
		t.Fatalf("department insert query = %q", state.execQueries)
	}
}

func TestMySQLStoreTransactionRollsBackWhenOutboxInsertFails(t *testing.T) {
	state := &transactionDriverState{failAtExec: 2}
	db := sql.OpenDB(transactionConnector{state: state})
	t.Cleanup(func() { _ = db.Close() })
	store, err := NewMySQLStore(db)
	if err != nil {
		t.Fatalf("NewMySQLStore() error = %v", err)
	}
	input := pendingInput("doc_sql_rollback", "ver_sql_rollback", "1.0", DepartmentJWC, "", true)
	err = store.WithTransaction(context.Background(), func(transaction Transaction) error {
		if err := transaction.InsertChunks(context.Background(), input.Chunks); err != nil {
			return err
		}
		return transaction.CreateOutboxEvent(context.Background(), input.Outbox)
	})
	if err == nil {
		t.Fatal("WithTransaction() error = nil")
	}
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.committed || !state.rolledBack {
		t.Fatalf("committed=%t rolledBack=%t", state.committed, state.rolledBack)
	}
}

type validationDriverState struct {
	mu         sync.Mutex
	queryCount int
	query      string
	rows       [][]driver.Value
}

type validationConnector struct{ state *validationDriverState }

func (c validationConnector) Connect(context.Context) (driver.Conn, error) {
	return &validationConn{state: c.state}, nil
}

func (c validationConnector) Driver() driver.Driver { return validationDriver{state: c.state} }

type validationDriver struct{ state *validationDriverState }

func (d validationDriver) Open(string) (driver.Conn, error) {
	return &validationConn{state: d.state}, nil
}

type validationConn struct{ state *validationDriverState }

func (c *validationConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("prepare is not supported")
}

func (c *validationConn) Close() error { return nil }

func (c *validationConn) Begin() (driver.Tx, error) {
	return nil, errors.New("transactions are not supported")
}

func (c *validationConn) QueryContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Rows, error) {
	c.state.mu.Lock()
	defer c.state.mu.Unlock()
	c.state.queryCount++
	c.state.query = query
	rows := make([][]driver.Value, len(c.state.rows))
	for index, row := range c.state.rows {
		rows[index] = append([]driver.Value(nil), row...)
	}
	return &validationRows{rows: rows}, nil
}

type validationRows struct {
	rows  [][]driver.Value
	index int
}

func (r *validationRows) Columns() []string {
	columns := make([]string, 34)
	for index := range columns {
		columns[index] = "column"
	}
	return columns
}

func (r *validationRows) Close() error { return nil }

func (r *validationRows) Next(destination []driver.Value) error {
	if r.index >= len(r.rows) {
		return io.EOF
	}
	copy(destination, r.rows[r.index])
	r.index++
	return nil
}

type transactionDriverState struct {
	mu          sync.Mutex
	execQueries []string
	failAtExec  int
	committed   bool
	rolledBack  bool
}

type transactionConnector struct{ state *transactionDriverState }

func (c transactionConnector) Connect(context.Context) (driver.Conn, error) {
	return &transactionConn{state: c.state}, nil
}

func (c transactionConnector) Driver() driver.Driver { return transactionDriver{state: c.state} }

type transactionDriver struct{ state *transactionDriverState }

func (d transactionDriver) Open(string) (driver.Conn, error) {
	return &transactionConn{state: d.state}, nil
}

type transactionConn struct{ state *transactionDriverState }

func (c *transactionConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("prepare is not supported")
}

func (c *transactionConn) Close() error { return nil }

func (c *transactionConn) Begin() (driver.Tx, error) { return &transactionTx{state: c.state}, nil }

func (c *transactionConn) BeginTx(context.Context, driver.TxOptions) (driver.Tx, error) {
	return &transactionTx{state: c.state}, nil
}

func (c *transactionConn) ExecContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Result, error) {
	c.state.mu.Lock()
	defer c.state.mu.Unlock()
	c.state.execQueries = append(c.state.execQueries, query)
	if c.state.failAtExec > 0 && len(c.state.execQueries) == c.state.failAtExec {
		return nil, errors.New("injected exec failure")
	}
	return driver.RowsAffected(1), nil
}

type transactionTx struct{ state *transactionDriverState }

func (t *transactionTx) Commit() error {
	t.state.mu.Lock()
	defer t.state.mu.Unlock()
	t.state.committed = true
	return nil
}

func (t *transactionTx) Rollback() error {
	t.state.mu.Lock()
	defer t.state.mu.Unlock()
	t.state.rolledBack = true
	return nil
}

var _ driver.QueryerContext = (*validationConn)(nil)
var _ driver.ConnBeginTx = (*transactionConn)(nil)
var _ driver.ExecerContext = (*transactionConn)(nil)

func TestOutboxPayloadIsStoredAsJSONBytes(t *testing.T) {
	event := pendingInput("doc_payload", "ver_payload", "1.0", DepartmentJWC, "", true).Outbox
	if !json.Valid(event.Payload) {
		t.Fatal("test event payload is not valid JSON")
	}
}
