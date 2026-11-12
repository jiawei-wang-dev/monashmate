package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/retrieval"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/retrieval/evaluation"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/config"
	elasticsearchplatform "github.com/jiawei-wang-dev/WatchOps-Lite/internal/platform/elasticsearch"
	mysqlplatform "github.com/jiawei-wang-dev/WatchOps-Lite/internal/platform/mysql"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/retrieval/embedding"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/retrieval/rerank"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	configPath := flag.String("config", configPathFromEnvironment(), "path to JSON configuration")
	datasetPath := flag.String("dataset", "testdata/eval/real_document_qa.json", "campus QA dataset")
	showRanks := flag.Bool("show-ranks", false, "write the first relevant rank per case to stderr")
	flag.Parse()
	cfg, err := config.Load(*configPath)
	if err != nil {
		return err
	}
	apiKey := strings.TrimSpace(os.Getenv(cfg.Embedding.APIKeyEnv))
	if !cfg.Embedding.Enabled || apiKey == "" {
		return fmt.Errorf("real embedding provider is required; enable embedding and set %s", cfg.Embedding.APIKeyEnv)
	}
	embedder, err := embedding.NewOpenAICompatible(embedding.OpenAICompatibleConfig{BaseURL: cfg.Embedding.BaseURL,
		APIKey: apiKey, Model: cfg.Embedding.Model, Dimension: cfg.Embedding.Dimension,
		Timeout: cfg.Embedding.RequestTimeout.Value()})
	if err != nil {
		return err
	}
	mysqlClient, err := mysqlplatform.New(mysqlplatform.Config{DSN: cfg.MySQL.DSN, MaxOpenConns: cfg.MySQL.MaxOpenConns,
		MaxIdleConns: cfg.MySQL.MaxIdleConns, ConnMaxLifetime: cfg.MySQL.ConnMaxLifetime.Value(),
		ConnMaxIdleTime: cfg.MySQL.ConnMaxIdleTime.Value(),
		RequestTimeout:  cfg.MySQL.RequestTimeout.Value()})
	if err != nil {
		return err
	}
	defer mysqlClient.Close()
	factStore, err := fact.NewMySQLStore(mysqlClient.DB())
	if err != nil {
		return err
	}
	facts, err := fact.NewService(factStore)
	if err != nil {
		return err
	}
	esClient, err := elasticsearchplatform.New(elasticsearchplatform.Config{Addresses: cfg.Elasticsearch.Addresses,
		Username: cfg.Elasticsearch.Username, Password: cfg.Elasticsearch.Password,
		RequestTimeout: cfg.Elasticsearch.RequestTimeout.Value()})
	if err != nil {
		return err
	}
	defer esClient.Close(context.Background())
	candidates, err := retrieval.NewElasticsearchStore(esClient, cfg.CampusPublishing.IndexName,
		cfg.Embedding.Model, cfg.Embedding.Dimension)
	if err != nil {
		return err
	}
	dataset, err := os.Open(*datasetPath)
	if err != nil {
		return err
	}
	defer dataset.Close()
	cases, err := evaluation.Load(dataset)
	if err != nil {
		return err
	}
	ruleFallback, _ := rerank.NewComposite(nil, rerank.NewRuleBased())
	type experiment struct {
		name   string
		mode   retrieval.Mode
		ranker rerank.Reranker
	}
	experiments := []experiment{{name: "bm25", mode: retrieval.ModeBM25},
		{name: "dense", mode: retrieval.ModeDense},
		{name: "hybrid_pre_rerank", mode: retrieval.ModeHybrid},
		{name: "hybrid_rerank", mode: retrieval.ModeHybrid, ranker: ruleFallback}}
	output := make(map[string]evaluation.Metrics, len(experiments))
	for _, experiment := range experiments {
		service, err := retrieval.NewService(candidates, facts, embedder, experiment.ranker, retrieval.Config{
			Mode: experiment.mode, BM25TopK: cfg.CampusRetrieval.BM25TopK,
			DenseTopK: cfg.CampusRetrieval.DenseTopK, FusionTopK: cfg.CampusRetrieval.FusionTopK,
			RerankTopK: cfg.CampusRetrieval.RerankTopK, FinalTopN: cfg.CampusRetrieval.FinalTopN,
			RRFK: cfg.CampusRetrieval.RRFK, EmbeddingModel: cfg.Embedding.Model,
			EmbeddingDimension: cfg.Embedding.Dimension,
		})
		if err != nil {
			return err
		}
		results := make(map[string][]retrieval.Result, len(cases))
		for _, item := range cases {
			response, err := service.Retrieve(context.Background(), retrieval.Request{Query: item.Query,
				AllowedDepartments: []fact.DepartmentID{item.DepartmentID}, AsOf: time.Now().UTC(), Mode: experiment.mode})
			if err != nil {
				return fmt.Errorf("%s case %s: %w", experiment.name, item.ID, err)
			}
			for _, result := range response.Results {
				if result.DepartmentID != item.DepartmentID {
					return fmt.Errorf("%s case %s: result outside requested department", experiment.name, item.ID)
				}
			}
			results[item.ID] = response.Results
			if *showRanks {
				fmt.Fprintf(os.Stderr, "%s %s first_relevant_rank=%d\n", experiment.name, item.ID,
					evaluation.FirstRelevantRank(item, response.Results))
			}
		}
		output[experiment.name] = evaluation.Calculate(cases, results)
	}
	encoded, err := json.MarshalIndent(output, "", "  ")
	if err != nil {
		return err
	}
	fmt.Println(string(encoded))
	return nil
}

func configPathFromEnvironment() string {
	if value := os.Getenv("WATCHOPS_CONFIG_FILE"); value != "" {
		return value
	}
	return "configs/config.json"
}
