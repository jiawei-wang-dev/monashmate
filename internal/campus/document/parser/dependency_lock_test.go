package parser

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestProductionParserDependenciesMatchFrozenBaseline(t *testing.T) {
	repositoryRoot := parserRepositoryRoot(t)
	requirements := readParserDependencyFile(t, filepath.Join(repositoryRoot, "workers/parser-python/requirements.txt"))
	for _, dependency := range []string{
		"pypdf==6.19.0",
		"python-docx==1.2.0",
		"lxml==6.1.3",
	} {
		if !containsExactLine(requirements, dependency) {
			t.Errorf("parser requirements must pin %q", dependency)
		}
	}

	dockerfile := readParserDependencyFile(t, filepath.Join(repositoryRoot, "Dockerfile"))
	if !strings.Contains(dockerfile, "FROM python:3.13.5-slim-bookworm AS parser-runtime") {
		t.Fatal("Docker parser runtime must pin Python 3.13.5")
	}
	if !strings.Contains(dockerfile, "FROM parser-runtime AS parser-gate") {
		t.Fatal("Dockerfile must expose the isolated parser reproducibility target")
	}
}

func parserRepositoryRoot(t *testing.T) string {
	t.Helper()
	_, filename, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("locate parser dependency test")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(filename), "../../../../"))
}

func readParserDependencyFile(t *testing.T, path string) string {
	t.Helper()
	value, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(value)
}

func containsExactLine(value, expected string) bool {
	for _, line := range strings.Split(value, "\n") {
		if strings.TrimSpace(line) == expected {
			return true
		}
	}
	return false
}
