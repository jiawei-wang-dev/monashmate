package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/publishing"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/readiness"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/config"
	es "github.com/jiawei-wang-dev/WatchOps-Lite/internal/platform/elasticsearch"
	mysql "github.com/jiawei-wang-dev/WatchOps-Lite/internal/platform/mysql"
)

func main() {
	path := flag.String("config", "configs/config.json", "configuration file")
	apply := flag.Bool("apply-migrations", false, "explicitly apply MySQL schema changes; otherwise verify the release pair read-only")
	prepare := flag.Bool("prepare-index", false, "create or update the explicitly configured candidate index mapping")
	flag.Parse()
	if err := run(*path, *apply, *prepare); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(path string, apply, prepare bool) error {
	if apply && prepare {
		return fmt.Errorf("run MySQL migration and index preparation separately")
	}
	cfg, err := config.Load(path)
	if err != nil {
		return fmt.Errorf("invalid release configuration")
	}
	db, err := mysql.New(mysql.Config{DSN: cfg.MySQL.DSN, MaxOpenConns: cfg.MySQL.MaxOpenConns,
		MaxIdleConns: cfg.MySQL.MaxIdleConns, ConnMaxLifetime: cfg.MySQL.ConnMaxLifetime.Value(),
		ConnMaxIdleTime: cfg.MySQL.ConnMaxIdleTime.Value(), RequestTimeout: cfg.MySQL.RequestTimeout.Value()})
	if err != nil {
		return fmt.Errorf("invalid MySQL release configuration")
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	if apply {
		if err := db.EnsureSchema(ctx); err != nil {
			return err
		}
		return db.VerifySchema(ctx)
	}
	index, err := es.New(es.Config{Addresses: cfg.Elasticsearch.Addresses, Username: cfg.Elasticsearch.Username,
		Password: cfg.Elasticsearch.Password, RequestTimeout: cfg.Elasticsearch.RequestTimeout.Value()})
	if err != nil {
		return fmt.Errorf("invalid Elasticsearch release configuration")
	}
	defer index.Close(context.Background())
	store, err := publishing.NewElasticsearchStoreWithVector(index, cfg.CampusPublishing.IndexName, cfg.Embedding.Dimension)
	if err != nil {
		return err
	}
	if prepare {
		if err := store.EnsureIndex(ctx); err != nil {
			return err
		}
	}
	if err := store.VerifyMapping(ctx); err != nil {
		return err
	}
	if prepare {
		return nil
	}
	count, err := readiness.ReconcileActiveIndex(ctx, db.DB(), index, cfg.CampusPublishing.IndexName, time.Now().UTC())
	if err != nil {
		return err
	}
	fmt.Printf("Campus storage release verified: %d active chunks in %s\n", count, cfg.CampusPublishing.IndexName)
	return nil
}
