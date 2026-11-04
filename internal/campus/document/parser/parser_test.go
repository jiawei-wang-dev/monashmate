package parser

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestGoParserFormatsAndNormalization(t *testing.T) {
	parser := NewGoParser()
	tests := []struct {
		name     string
		input    ParseInput
		wantType BlockType
		wantText string
	}{
		{name: "text heading", input: ParseInput{Filename: "policy.txt", Content: []byte("第一章 总则\n第一条 原文。")}, wantType: BlockHeading, wantText: "第一章 总则"},
		{name: "markdown table", input: ParseInput{Filename: "policy.md", Content: []byte("# 选课办法\n\nA | B\n---|---\n1 | 2")}, wantType: BlockTable, wantText: "A | B"},
		{name: "html list", input: ParseInput{Filename: "policy.html", Content: []byte("<html><title>政策</title><body><h2>第二章</h2><ul><li>第一项</li></ul></body></html>")}, wantType: BlockList, wantText: "第一项"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			document, err := parser.Parse(context.Background(), test.input)
			if err != nil {
				t.Fatal(err)
			}
			document, err = Normalize(document)
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, block := range document.Blocks {
				if block.Type == test.wantType && strings.Contains(block.Content, test.wantText) {
					found = true
					if len(block.SectionPath) == 0 {
						t.Fatal("normalized block has no section path")
					}
				}
				if block.Page != nil {
					t.Fatal("non-paginated format must not invent page numbers")
				}
			}
			if !found {
				t.Fatalf("did not find %s block containing %q: %#v", test.wantType, test.wantText, document.Blocks)
			}
			if ParserStrategyVersion(document) == LegacyUnknownStrategyVersion ||
				ParserWorkerVersion(document) != GoWorkerStrategyVersion ||
				DocumentNormalizationStrategyVersion(document) != NormalizationStrategyVersion {
				t.Fatalf("parser versions = %#v", document.Metadata)
			}
		})
	}
}

func TestNormalizePreservesPolicyPunctuationAndHeadingHierarchy(t *testing.T) {
	document, err := Normalize(ParsedDocument{Title: " 退课管理办法 ", Blocks: []Block{
		{Type: BlockHeading, HeadingLevel: 1, Content: "第三章  退课流程"},
		{Type: BlockHeading, HeadingLevel: 2, Content: "第十二条"},
		{Type: BlockParagraph, Content: "学生\x00  应在  2026年7月10日前，提交申请。"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	last := document.Blocks[len(document.Blocks)-1]
	wantPath := []string{"退课管理办法", "第三章 退课流程", "第十二条"}
	if strings.Join(last.SectionPath, "/") != strings.Join(wantPath, "/") {
		t.Fatalf("section path = %#v", last.SectionPath)
	}
	if last.Content != "学生 应在 2026年7月10日前，提交申请。" {
		t.Fatalf("content = %q", last.Content)
	}
}

func TestNormalizePreservesCompleteChineseText(t *testing.T) {
	document, err := Normalize(ParsedDocument{Title: "安全提示", Blocks: []Block{
		{Type: BlockList, Content: "台风期间杜绝围观风雨、涉水拍照，注意安全。"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if got := document.Blocks[0].Content; got != "台风期间杜绝围观风雨、涉水拍照，注意安全。" {
		t.Fatalf("normalized content = %q", got)
	}
}

func TestNormalizeMarksUnversionedParserInputAsLegacyUnknown(t *testing.T) {
	document, err := Normalize(ParsedDocument{Title: "Legacy", Blocks: []Block{{Type: BlockParagraph, Content: "content"}}})
	if err != nil {
		t.Fatal(err)
	}
	if ParserStrategyVersion(document) != LegacyUnknownStrategyVersion ||
		ParserWorkerVersion(document) != LegacyUnknownStrategyVersion ||
		DocumentNormalizationStrategyVersion(document) != NormalizationStrategyVersion {
		t.Fatalf("legacy versions = %#v", document.Metadata)
	}
}

func TestRouterRejectsUnsupportedAndEmptyDocuments(t *testing.T) {
	router, err := NewRouter(NewGoParser(), NewGoParser())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := router.Parse(context.Background(), ParseInput{Filename: "policy.exe", Content: []byte("x")}); !errors.Is(err, ErrUnsupportedFormat) {
		t.Fatalf("unsupported error = %v", err)
	}
	if _, err := router.Parse(context.Background(), ParseInput{Filename: "policy.txt", Content: []byte(" \n")}); !errors.Is(err, ErrEmptyDocument) {
		t.Fatalf("empty error = %v", err)
	}
}

func TestPythonWorkerHonorsContextTimeout(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test script uses python3")
	}
	script := filepath.Join(t.TempDir(), "slow.py")
	if err := os.WriteFile(script, []byte("import time\ntime.sleep(5)\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	worker, err := NewPythonWorker("python3", script)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	_, err = worker.Parse(ctx, ParseInput{Filename: "test.pdf", Content: []byte("pdf")})
	if !errors.Is(err, ErrParseTimeout) {
		t.Fatalf("Parse() error = %v", err)
	}
}
