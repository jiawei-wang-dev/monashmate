package mysqlmigrations

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strings"
	"time"
)

const migrationLockName = "watchops_lite_mysql_migrations"

//go:embed *.up.sql
var migrationFiles embed.FS

type Migration struct {
	Version    string
	Statements []string
}

func List() ([]Migration, error) {
	entries, err := fs.Glob(migrationFiles, "*.up.sql")
	if err != nil {
		return nil, fmt.Errorf("list MySQL migrations: %w", err)
	}
	sort.Strings(entries)
	migrations := make([]Migration, 0, len(entries))
	for _, name := range entries {
		content, err := migrationFiles.ReadFile(name)
		if err != nil {
			return nil, fmt.Errorf("read MySQL migration %s: %w", name, err)
		}
		statements := splitStatements(string(content))
		if len(statements) == 0 {
			return nil, fmt.Errorf("MySQL migration %s is empty", name)
		}
		migrations = append(migrations, Migration{Version: name, Statements: statements})
	}
	return migrations, nil
}

// Apply runs versioned migrations in lexical order. MySQL implicitly commits
// DDL, so every statement is idempotent and a migration is recorded only after
// all of its statements complete. The advisory lock serializes runners.
func Apply(ctx context.Context, db *sql.DB) error {
	if db == nil {
		return errors.New("MySQL migration database is required")
	}
	migrations, err := List()
	if err != nil {
		return err
	}
	connection, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("acquire MySQL migration connection: %w", err)
	}
	defer connection.Close()

	var acquired sql.NullInt64
	if err := connection.QueryRowContext(ctx, "SELECT GET_LOCK(?, 10)", migrationLockName).Scan(&acquired); err != nil {
		return fmt.Errorf("acquire MySQL migration lock: %w", err)
	}
	if !acquired.Valid || acquired.Int64 != 1 {
		return errors.New("acquire MySQL migration lock: timed out")
	}
	defer func() {
		releaseContext, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		var released sql.NullInt64
		_ = connection.QueryRowContext(
			releaseContext,
			"SELECT RELEASE_LOCK(?)",
			migrationLockName,
		).Scan(&released)
	}()

	if _, err := connection.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version VARCHAR(255) PRIMARY KEY,
			applied_at DATETIME(6) NOT NULL
		) ENGINE=InnoDB CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci`); err != nil {
		return fmt.Errorf("create MySQL migration ledger: %w", err)
	}
	for _, migration := range migrations {
		var count int
		if err := connection.QueryRowContext(
			ctx,
			"SELECT COUNT(*) FROM schema_migrations WHERE version = ?",
			migration.Version,
		).Scan(&count); err != nil {
			return fmt.Errorf("check MySQL migration %s: %w", migration.Version, err)
		}
		if count > 0 {
			continue
		}
		if migration.Version == "0009_department_service_keys.up.sql" {
			if err := applyDepartmentKeys(ctx, connection, migration); err != nil {
				return err
			}
			continue
		}
		if migration.Version == "0008_department_chunk_cascade.up.sql" {
			var applied int
			if err := connection.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.REFERENTIAL_CONSTRAINTS
				WHERE CONSTRAINT_SCHEMA=DATABASE() AND TABLE_NAME='campus_chunks'
				AND CONSTRAINT_NAME='fk_campus_chunks_document_department_cascade'
				AND UPDATE_RULE='CASCADE' AND DELETE_RULE='RESTRICT'`).Scan(&applied); err != nil {
				return err
			}
			if applied == 1 {
				migration.Statements = nil
			}
		}
		for index, statement := range migration.Statements {
			if _, err := connection.ExecContext(ctx, statement); err != nil {
				return fmt.Errorf("apply MySQL migration %s statement %d: %w", migration.Version, index+1, err)
			}
		}
		if _, err := connection.ExecContext(
			ctx,
			"INSERT INTO schema_migrations (version, applied_at) VALUES (?, UTC_TIMESTAMP(6))",
			migration.Version,
		); err != nil {
			return fmt.Errorf("record MySQL migration %s: %w", migration.Version, err)
		}
	}
	return nil
}

func applyDepartmentKeys(ctx context.Context, connection *sql.Conn, migration Migration) error {
	tx, err := connection.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = tx.Rollback()
		_, _ = connection.ExecContext(cleanup, "DROP TEMPORARY TABLE IF EXISTS department_key_map")
	}()
	for index, statement := range migration.Statements {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("apply MySQL migration %s statement %d: %w", migration.Version, index+1, err)
		}
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO schema_migrations (version, applied_at) VALUES (?, UTC_TIMESTAMP(6))", migration.Version); err != nil {
		return err
	}
	return tx.Commit()
}

func splitStatements(source string) []string {
	lines := strings.Split(source, "\n")
	filtered := make([]string, 0, len(lines))
	for _, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "--") {
			continue
		}
		filtered = append(filtered, line)
	}
	parts := strings.Split(strings.Join(filtered, "\n"), ";")
	statements := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			statements = append(statements, part)
		}
	}
	return statements
}
