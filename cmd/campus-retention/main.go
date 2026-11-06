package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/learning"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/config"
	mysqlplatform "github.com/jiawei-wang-dev/WatchOps-Lite/internal/platform/mysql"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "campus retention failed:", err)
		os.Exit(1)
	}
}

func run() error {
	configPath := flag.String("config", "configs/config.json", "configuration file")
	dryRun := flag.Bool("dry-run", true, "report eligible traces without deleting")
	batchSize := flag.Int("batch-size", 100, "maximum traces to delete")
	cutoffValue := flag.String("cutoff", "", "RFC3339 cutoff (defaults to now)")
	flag.Parse()
	cfg, err := config.Load(*configPath)
	if err != nil {
		return err
	}
	if !cfg.MySQL.Enabled {
		return fmt.Errorf("campus retention requires MySQL")
	}
	cutoff := time.Now().UTC()
	if *cutoffValue != "" {
		cutoff, err = time.Parse(time.RFC3339, *cutoffValue)
		if err != nil {
			return fmt.Errorf("parse cutoff: %w", err)
		}
	}
	client, err := mysqlplatform.New(mysqlplatform.Config{DSN: cfg.MySQL.DSN, MaxOpenConns: cfg.MySQL.MaxOpenConns,
		MaxIdleConns: cfg.MySQL.MaxIdleConns, ConnMaxLifetime: cfg.MySQL.ConnMaxLifetime.Value(),
		ConnMaxIdleTime: cfg.MySQL.ConnMaxIdleTime.Value(),
		RequestTimeout:  cfg.MySQL.RequestTimeout.Value()})
	if err != nil {
		return err
	}
	defer client.Close()
	store, err := learning.NewMySQLStore(client.DB())
	if err != nil {
		return err
	}
	service, err := learning.NewRetentionService(store)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	result, err := service.Cleanup(ctx, cutoff, *batchSize, *dryRun)
	if err != nil {
		return err
	}
	fmt.Printf("eligible=%d deleted=%d dry_run=%t cutoff=%s\n", result.Eligible, result.Deleted, result.DryRun, cutoff.Format(time.RFC3339))
	return nil
}
