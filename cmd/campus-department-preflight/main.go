package main

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := mysql.ParseDSN(os.Getenv("WATCHOPS_MYSQL_DSN"))
	if err != nil || cfg.Net != "tcp" || cfg.Addr != "127.0.0.1:3306" || cfg.DBName != "watchops_monashmate_preview_test" {
		return fmt.Errorf("local MonashMate preview database DSN required")
	}
	db, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		return err
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return err
	}
	defer tx.Rollback()

	rows, err := tx.QueryContext(ctx, `SELECT TABLE_NAME, COLUMN_NAME, REFERENCED_TABLE_NAME, REFERENCED_COLUMN_NAME
		FROM information_schema.KEY_COLUMN_USAGE
		WHERE TABLE_SCHEMA = DATABASE() AND REFERENCED_TABLE_NAME IN ('campus_departments', 'campus_documents')
		ORDER BY TABLE_NAME, COLUMN_NAME`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var table, column, targetTable, targetColumn string
		if err := rows.Scan(&table, &column, &targetTable, &targetColumn); err != nil {
			return err
		}
		fmt.Printf("foreign_key %s.%s -> %s.%s\n", table, column, targetTable, targetColumn)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, department := range fact.FrozenDepartments() {
		key := fact.DepartmentServiceKey(department.ID)
		var oldCount, newCount, documents, chunks, scopes int
		err := tx.QueryRowContext(ctx, `SELECT
			(SELECT COUNT(*) FROM campus_departments WHERE id=?),
			(SELECT COUNT(*) FROM campus_departments WHERE id=?),
			(SELECT COUNT(*) FROM campus_documents WHERE department_id=?),
			(SELECT COUNT(*) FROM campus_chunks WHERE department_id=?),
			(SELECT COUNT(*) FROM campus_user_department_scopes WHERE department_id=?)`,
			fact.LegacyDepartmentKey(department.ID), key, fact.LegacyDepartmentKey(department.ID),
			fact.LegacyDepartmentKey(department.ID), fact.LegacyDepartmentKey(department.ID)).
			Scan(&oldCount, &newCount, &documents, &chunks, &scopes)
		if err != nil {
			return err
		}
		fmt.Printf("%s -> %s: old=%d new=%d documents=%d chunks=%d scopes=%d\n",
			fact.LegacyDepartmentKey(department.ID), key, oldCount, newCount, documents, chunks, scopes)
		if oldCount != 1 || newCount != 0 {
			return fmt.Errorf("unexpected source or destination for %s", department.ID)
		}
	}
	return tx.Commit()
}
