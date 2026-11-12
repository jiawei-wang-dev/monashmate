package mysqlmigrations

import (
	"context"
	"database/sql"
	"fmt"
)

// Verify checks the migration ledger without applying DDL.
func Verify(ctx context.Context, db *sql.DB) error {
	expected, err := List()
	if err != nil {
		return err
	}
	rows, err := db.QueryContext(ctx, "SELECT version FROM schema_migrations")
	if err != nil {
		return fmt.Errorf("read MySQL migration ledger: %w", err)
	}
	defer rows.Close()
	applied := map[string]bool{}
	for rows.Next() {
		var version string
		if err := rows.Scan(&version); err != nil {
			return err
		}
		applied[version] = true
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, migration := range expected {
		if !applied[migration.Version] {
			return fmt.Errorf("MySQL migration %s has not been applied", migration.Version)
		}
		delete(applied, migration.Version)
	}
	if len(applied) != 0 {
		return fmt.Errorf("MySQL migration ledger contains versions unknown to this build")
	}
	return nil
}
