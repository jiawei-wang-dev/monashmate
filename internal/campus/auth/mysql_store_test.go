package auth

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
)

func TestMySQLStoreLoadsCurrentUserAndDepartmentScopes(t *testing.T) {
	now := time.Date(2026, 10, 20, 12, 0, 0, 0, time.UTC)
	state := &authQueryState{
		userRows: [][]driver.Value{{
			"user_jwc", "jwc_admin", "JWC Admin", "$2a$10$hash",
			string(RoleDepartmentAdmin), string(UserActive), now, now,
		}},
		scopeRows: [][]driver.Value{{string(fact.DepartmentJWC)}, {string(fact.DepartmentCWC)}},
	}
	db := sql.OpenDB(authQueryConnector{state: state})
	t.Cleanup(func() { _ = db.Close() })
	store, err := NewMySQLStore(db)
	if err != nil {
		t.Fatalf("NewMySQLStore() error = %v", err)
	}

	user, err := store.FindUserByUsername(context.Background(), "jwc_admin")
	if err != nil {
		t.Fatalf("FindUserByUsername() error = %v", err)
	}
	if user.ID != "user_jwc" || user.Role != RoleDepartmentAdmin || user.Status != UserActive {
		t.Fatalf("user = %#v", user)
	}
	scopes, err := store.ListDepartmentScopes(context.Background(), user.ID)
	if err != nil {
		t.Fatalf("ListDepartmentScopes() error = %v", err)
	}
	if len(scopes) != 2 || scopes[0] != fact.DepartmentJWC || scopes[1] != fact.DepartmentCWC {
		t.Fatalf("scopes = %v", scopes)
	}
	state.mu.Lock()
	defer state.mu.Unlock()
	if len(state.queries) != 2 || !strings.Contains(state.queries[0], "FROM campus_users") ||
		!strings.Contains(state.queries[1], "FROM campus_user_department_scopes") {
		t.Fatalf("queries = %q", state.queries)
	}
}

func TestMySQLStoreMapsMissingUser(t *testing.T) {
	state := &authQueryState{}
	db := sql.OpenDB(authQueryConnector{state: state})
	t.Cleanup(func() { _ = db.Close() })
	store, err := NewMySQLStore(db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetUser(context.Background(), "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetUser() error = %v, want ErrNotFound", err)
	}
}

type authQueryState struct {
	mu        sync.Mutex
	queries   []string
	userRows  [][]driver.Value
	scopeRows [][]driver.Value
}

type authQueryConnector struct{ state *authQueryState }

func (c authQueryConnector) Connect(context.Context) (driver.Conn, error) {
	return &authQueryConn{state: c.state}, nil
}

func (c authQueryConnector) Driver() driver.Driver { return authQueryDriver{state: c.state} }

type authQueryDriver struct{ state *authQueryState }

func (d authQueryDriver) Open(string) (driver.Conn, error) {
	return &authQueryConn{state: d.state}, nil
}

type authQueryConn struct{ state *authQueryState }

func (c *authQueryConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("prepare is not supported")
}

func (c *authQueryConn) Close() error { return nil }

func (c *authQueryConn) Begin() (driver.Tx, error) {
	return nil, errors.New("transactions are not supported")
}

func (c *authQueryConn) QueryContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Rows, error) {
	c.state.mu.Lock()
	defer c.state.mu.Unlock()
	c.state.queries = append(c.state.queries, query)
	if strings.Contains(query, "campus_user_department_scopes") {
		return newAuthRows(1, c.state.scopeRows), nil
	}
	return newAuthRows(8, c.state.userRows), nil
}

type authRows struct {
	columns []string
	rows    [][]driver.Value
	index   int
}

func newAuthRows(columnCount int, rows [][]driver.Value) *authRows {
	columns := make([]string, columnCount)
	for index := range columns {
		columns[index] = "column"
	}
	cloned := make([][]driver.Value, len(rows))
	for index, row := range rows {
		cloned[index] = append([]driver.Value(nil), row...)
	}
	return &authRows{columns: columns, rows: cloned}
}

func (r *authRows) Columns() []string { return r.columns }

func (r *authRows) Close() error { return nil }

func (r *authRows) Next(destination []driver.Value) error {
	if r.index >= len(r.rows) {
		return io.EOF
	}
	copy(destination, r.rows[r.index])
	r.index++
	return nil
}

var _ driver.QueryerContext = (*authQueryConn)(nil)
