package parser

import (
	"bytes"
	"context"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

var (
	markdownHeading = regexp.MustCompile(`^(#{1,6})\s+(.+)$`)
	listLine        = regexp.MustCompile(`^\s*(?:[-*+•·]|\d+[.、．]|[（(][一二三四五六七八九十百\d]+[)）])\s*(.+)$`)
	policyHeading   = regexp.MustCompile(`^(?:第[一二三四五六七八九十百千万\d]+[章节部分篇编]|[一二三四五六七八九十百]+、|\d+[.、．]\s*\D)`)
)

type GoParser struct{}

func NewGoParser() *GoParser { return &GoParser{} }

func (p *GoParser) Parse(ctx context.Context, input ParseInput) (ParsedDocument, error) {
	if err := ctx.Err(); err != nil {
		return ParsedDocument{}, fmt.Errorf("%w: %v", ErrParseTimeout, err)
	}
	extension := strings.ToLower(filepath.Ext(input.Filename))
	switch extension {
	case ".txt":
		return parseText(input)
	case ".md", ".markdown":
		return parseMarkdown(input)
	case ".html", ".htm":
		return parseHTML(input)
	default:
		return ParsedDocument{}, fmt.Errorf("%w: %q", ErrUnsupportedFormat, extension)
	}
}

func parseText(input ParseInput) (ParsedDocument, error) {
	if len(bytes.TrimSpace(input.Content)) == 0 {
		return ParsedDocument{}, ErrEmptyDocument
	}
	blocks := make([]Block, 0)
	for _, raw := range strings.Split(strings.ReplaceAll(string(input.Content), "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		block := Block{Type: BlockParagraph, Content: line}
		if policyHeading.MatchString(line) && len([]rune(line)) <= 80 {
			block.Type, block.HeadingLevel = BlockHeading, headingLevel(line)
		} else if listLine.MatchString(line) {
			block.Type = BlockList
		}
		blocks = append(blocks, block)
	}
	return ParsedDocument{Title: stem(input.Filename), Blocks: blocks, Metadata: parserMetadata("txt", TextParserStrategyVersion)}, nil
}

func parseMarkdown(input ParseInput) (ParsedDocument, error) {
	if len(bytes.TrimSpace(input.Content)) == 0 {
		return ParsedDocument{}, ErrEmptyDocument
	}
	lines := strings.Split(strings.ReplaceAll(string(input.Content), "\r\n", "\n"), "\n")
	blocks := make([]Block, 0)
	title := stem(input.Filename)
	for index := 0; index < len(lines); {
		line := strings.TrimSpace(lines[index])
		if line == "" {
			index++
			continue
		}
		if match := markdownHeading.FindStringSubmatch(line); match != nil {
			level := len(match[1])
			content := strings.TrimSpace(match[2])
			blocks = append(blocks, Block{Type: BlockHeading, HeadingLevel: level, Content: content})
			if level == 1 && title == stem(input.Filename) {
				title = content
			}
			index++
			continue
		}
		if strings.Contains(line, "|") {
			table := make([]string, 0)
			for index < len(lines) && strings.Contains(lines[index], "|") {
				row := strings.TrimSpace(lines[index])
				if row != "" && !isMarkdownSeparator(row) {
					table = append(table, strings.Trim(row, "| "))
				}
				index++
			}
			if len(table) > 0 {
				blocks = append(blocks, Block{Type: BlockTable, Content: strings.Join(table, "\n")})
			}
			continue
		}
		blockType := BlockParagraph
		if listLine.MatchString(line) {
			blockType = BlockList
		}
		blocks = append(blocks, Block{Type: blockType, Content: line})
		index++
	}
	return ParsedDocument{Title: title, Blocks: blocks, Metadata: parserMetadata("markdown", MarkdownParserStrategyVersion)}, nil
}

func parseHTML(input ParseInput) (ParsedDocument, error) {
	root, err := html.Parse(bytes.NewReader(input.Content))
	if err != nil {
		return ParsedDocument{}, fmt.Errorf("%w: HTML: %v", ErrCorruptedDocument, err)
	}
	title := stem(input.Filename)
	blocks := make([]Block, 0)
	var visit func(*html.Node)
	visit = func(node *html.Node) {
		if node.Type == html.ElementNode {
			name := strings.ToLower(node.Data)
			if name == "script" || name == "style" {
				return
			}
			if name == "title" {
				if value := nodeText(node); value != "" {
					title = value
				}
				return
			}
			if len(name) == 2 && name[0] == 'h' {
				level, conversionErr := strconv.Atoi(name[1:])
				if conversionErr == nil && level >= 1 && level <= 6 {
					if value := nodeText(node); value != "" {
						blocks = append(blocks, Block{Type: BlockHeading, HeadingLevel: level, Content: value})
					}
					return
				}
			}
			switch name {
			case "p":
				if value := nodeText(node); value != "" {
					blocks = append(blocks, Block{Type: BlockParagraph, Content: value})
				}
				return
			case "li":
				if value := nodeText(node); value != "" {
					blocks = append(blocks, Block{Type: BlockList, Content: value})
				}
				return
			case "table":
				if value := tableText(node); value != "" {
					blocks = append(blocks, Block{Type: BlockTable, Content: value})
				}
				return
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			visit(child)
		}
	}
	visit(root)
	if len(blocks) == 0 {
		return ParsedDocument{}, ErrEmptyDocument
	}
	return ParsedDocument{Title: title, Blocks: blocks, Metadata: parserMetadata("html", HTMLParserStrategyVersion)}, nil
}

func parserMetadata(format, strategy string) map[string]any {
	return map[string]any{
		"format":                      format,
		MetadataParserStrategyVersion: strategy,
		MetadataParserWorkerVersion:   GoWorkerStrategyVersion,
	}
}

func nodeText(node *html.Node) string {
	var values []string
	var visit func(*html.Node)
	visit = func(current *html.Node) {
		if current.Type == html.TextNode {
			if value := strings.TrimSpace(current.Data); value != "" {
				values = append(values, value)
			}
		}
		for child := current.FirstChild; child != nil; child = child.NextSibling {
			visit(child)
		}
	}
	visit(node)
	return strings.Join(values, " ")
}

func tableText(node *html.Node) string {
	rows := make([]string, 0)
	var visit func(*html.Node)
	visit = func(current *html.Node) {
		if current.Type == html.ElementNode && strings.EqualFold(current.Data, "tr") {
			cells := make([]string, 0)
			for child := current.FirstChild; child != nil; child = child.NextSibling {
				if child.Type == html.ElementNode && (strings.EqualFold(child.Data, "td") || strings.EqualFold(child.Data, "th")) {
					cells = append(cells, nodeText(child))
				}
			}
			if len(cells) > 0 {
				rows = append(rows, strings.Join(cells, " | "))
			}
			return
		}
		for child := current.FirstChild; child != nil; child = child.NextSibling {
			visit(child)
		}
	}
	visit(node)
	return strings.Join(rows, "\n")
}

func stem(filename string) string {
	base := filepath.Base(strings.ReplaceAll(filename, "\\", "/"))
	return strings.TrimSuffix(base, filepath.Ext(base))
}

func headingLevel(value string) int {
	if strings.Contains(value, "章") || strings.Contains(value, "篇") || strings.Contains(value, "编") {
		return 1
	}
	return 2
}

func isMarkdownSeparator(value string) bool {
	value = strings.ReplaceAll(strings.Trim(value, "| "), " ", "")
	if value == "" {
		return false
	}
	for _, part := range strings.Split(value, "|") {
		part = strings.Trim(part, ":")
		if len(part) < 3 || strings.Trim(part, "-") != "" {
			return false
		}
	}
	return true
}

var _ Parser = (*GoParser)(nil)
