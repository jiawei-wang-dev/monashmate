package main

import (
	"testing"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/config"
)

func TestValidateGateConfigurationRequiresSiliconFlowBGEAndIsolatedV3(t *testing.T) {
	cfg := config.Default()
	cfg.Embedding.Enabled = true
	cfg.Embedding.Provider = "openai_compatible"
	cfg.Embedding.BaseURL = "https://api.siliconflow.cn/v1"
	cfg.Embedding.Model = "BAAI/bge-m3"
	cfg.Embedding.Dimension = 1024
	cfg.MySQL.Enabled = true
	cfg.Elasticsearch.Enabled = true
	cfg.CampusPublishing.IndexName = "monashmate-campus-chunks-v3-bge-m3-test"
	if err := validateGateConfiguration(cfg); err != nil {
		t.Fatal(err)
	}
	cfg.Embedding.Dimension = 1536
	if err := validateGateConfiguration(cfg); err == nil {
		t.Fatal("1536-dimensional gate configuration was accepted")
	}
}

func TestSummarizeDurations(t *testing.T) {
	metrics := summarizeDurations([]time.Duration{time.Millisecond, 3 * time.Millisecond, 2 * time.Millisecond})
	if metrics.Count != 3 || metrics.AverageMS != 2 || metrics.P95MS != 3 || metrics.TotalMS != 6 {
		t.Fatalf("metrics = %#v", metrics)
	}
}
