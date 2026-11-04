package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/baseline"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "BASELINE REPRODUCIBILITY: FAIL")
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	manifestPath := flag.String("manifest", "docs/migration/baselines/campus-retrieval-bge-m3-gate-11a67-25c.json", "baseline manifest")
	assetRoot := flag.String("asset-root", os.Getenv("WATCHOPS_CAMPUS_ASSET_ROOT"), "controlled source repository root")
	python := flag.String("python", os.Getenv("WATCHOPS_CAMPUS_PARSER_PYTHON"), "Python executable with parser dependencies")
	flag.Parse()
	if *assetRoot == "" || *python == "" {
		return fmt.Errorf("asset root and parser Python are required")
	}
	manifest, err := baseline.Load(*manifestPath)
	if err != nil {
		return err
	}
	repositoryRoot, err := filepath.Abs(".")
	if err != nil {
		return err
	}
	report, err := baseline.Verify(context.Background(), manifest, repositoryRoot, *assetRoot, *python)
	if err != nil {
		return err
	}
	fmt.Printf("BASELINE ID: %s\n\n", report.BaselineID)
	fmt.Printf("DOCUMENTS: %d/%d\n", report.DocumentsActual, report.DocumentsExpected)
	fmt.Printf("CHUNKS: %d/%d\n", report.ChunksActual, report.ChunksExpected)
	fmt.Printf("QA: %d/%d\n\n", report.QAActual, report.QAExpected)
	fmt.Printf("PARSER VERSION: %s\n", pass(report.ParserVersion))
	fmt.Printf("CHUNKER VERSION: %s\n", pass(report.ChunkerVersion))
	fmt.Printf("CONTENT HASH: %s\n", pass(report.ContentHash))
	fmt.Printf("CHUNK ID STABILITY: %s\n", pass(report.ChunkIDStability))
	fmt.Printf("DOCUMENT SHA256: %s\n", pass(report.DocumentSHA256))
	fmt.Printf("EXPECTED TERMS: %s\n\n", pass(report.ExpectedTerms))
	fmt.Println("BASELINE REPRODUCIBILITY: PASS")
	return nil
}

func pass(value bool) string {
	if value {
		return "PASS"
	}
	return "FAIL"
}
