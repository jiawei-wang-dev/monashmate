package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/readiness"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/config"
)

// This command validates real-provider eligibility only. A PASS still requires
// the provider-specific controlled evaluation to be executed and recorded; the
// command never substitutes deterministic models for missing providers.
func main() {
	configPath := flag.String("config", "configs/config.json", "configuration file")
	flag.Parse()
	cfg, err := config.Load(*configPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "load configuration:", err)
		os.Exit(1)
	}
	results := readiness.AssessRealModelGates(cfg, os.Getenv)
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(results); err != nil {
		fmt.Fprintln(os.Stderr, "encode gate report:", err)
		os.Exit(1)
	}
	for _, result := range results {
		if result.State != readiness.GatePass {
			os.Exit(2)
		}
	}
}
