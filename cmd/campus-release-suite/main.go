package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	_ "github.com/go-sql-driver/mysql"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/learning"
)

func main() {
	path := flag.String("file", "", "reviewed JSON array of release replay cases")
	install := flag.Bool("install", false, "install the suite into the configured MySQL database")
	flag.Parse()
	if err := run(*path, *install); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(path string, install bool) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	var cases []learning.ReplayCase
	dec := json.NewDecoder(io.LimitReader(file, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cases); err != nil {
		return err
	}
	if dec.Decode(new(any)) != io.EOF {
		return fmt.Errorf("release suite file must contain exactly one JSON array")
	}
	if err := learning.ValidateReleaseCases(cases); err != nil {
		return err
	}
	if !install {
		fmt.Printf("Release suite structure verified: %d cases\n", len(cases))
		return nil
	}
	dsn := os.Getenv("WATCHOPS_MYSQL_DSN")
	if dsn == "" {
		return fmt.Errorf("WATCHOPS_MYSQL_DSN is required to install the release suite")
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return fmt.Errorf("invalid MySQL DSN")
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := learning.InstallReleaseSuite(ctx, db, cases); err != nil {
		return err
	}
	fmt.Printf("Release suite installed: %d cases\n", len(cases))
	return nil
}
