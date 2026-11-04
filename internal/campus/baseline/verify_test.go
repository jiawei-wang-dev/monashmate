package baseline

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestControlledBaselineIsReproducible(t *testing.T) {
	assetRoot := os.Getenv("WATCHOPS_CAMPUS_ASSET_ROOT")
	python := os.Getenv("WATCHOPS_CAMPUS_PARSER_PYTHON")
	if assetRoot == "" || python == "" {
		t.Skip("real controlled assets require WATCHOPS_CAMPUS_ASSET_ROOT and WATCHOPS_CAMPUS_PARSER_PYTHON")
	}
	root := repositoryRoot(t)
	manifest, err := Load(filepath.Join(root, "docs/migration/baselines/campus-retrieval-bge-m3-gate-11a67-25c.json"))
	if err != nil {
		t.Fatal(err)
	}
	report, err := Verify(context.Background(), manifest, root, assetRoot, python)
	if err != nil {
		t.Fatal(err)
	}
	if report.DocumentsActual != 7 || report.ChunksActual != 25 || report.QAActual != 10 ||
		!report.ParserVersion || !report.ChunkerVersion || !report.ContentHash ||
		!report.ChunkIDStability || !report.DocumentSHA256 || !report.ExpectedTerms {
		t.Fatalf("verification report = %#v", report)
	}
}

func TestControlledVersionIDIsStableAndSourceSpecific(t *testing.T) {
	first := ControlledVersionID("policy.pdf", "abc")
	if first != ControlledVersionID("policy.pdf", "abc") || first == ControlledVersionID("policy.pdf", "def") {
		t.Fatalf("controlled version IDs are not stable/source-specific: %q", first)
	}
}

func repositoryRoot(t *testing.T) string {
	t.Helper()
	_, filename, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve repository root")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(filename), "../../.."))
}
