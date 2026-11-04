package parser

import (
	"fmt"
	"strings"
	"unicode"
)

// Normalize preserves policy wording while removing invisible controls and
// unstable whitespace. It also derives a format-independent section path.
func Normalize(document ParsedDocument) (ParsedDocument, error) {
	if document.Metadata == nil {
		document.Metadata = map[string]any{}
	}
	if ParserStrategyVersion(document) == LegacyUnknownStrategyVersion {
		document.Metadata[MetadataParserStrategyVersion] = LegacyUnknownStrategyVersion
	}
	if ParserWorkerVersion(document) == LegacyUnknownStrategyVersion {
		document.Metadata[MetadataParserWorkerVersion] = LegacyUnknownStrategyVersion
	}
	document.Metadata[MetadataNormalizationStrategyVersion] = NormalizationStrategyVersion
	document.Title = normalizeLine(document.Title)
	if document.Title == "" {
		return ParsedDocument{}, fmt.Errorf("%w: title is empty", ErrEmptyDocument)
	}

	blocks := make([]Block, 0, len(document.Blocks))
	headingStack := make([]string, 0, 6)
	for _, source := range document.Blocks {
		block := source
		if block.Type == BlockTable {
			block.Content = normalizeTable(block.Content)
		} else {
			block.Content = normalizeLine(block.Content)
		}
		if block.Content == "" {
			continue
		}
		if block.Metadata == nil {
			block.Metadata = map[string]any{}
		}
		if block.Type == BlockHeading {
			if block.HeadingLevel < 1 {
				block.HeadingLevel = 1
			}
			if block.HeadingLevel > 6 {
				block.HeadingLevel = 6
			}
			for len(headingStack) >= block.HeadingLevel {
				headingStack = headingStack[:len(headingStack)-1]
			}
			for len(headingStack) < block.HeadingLevel-1 {
				headingStack = append(headingStack, "")
			}
			headingStack = append(headingStack, block.Content)
		}
		block.SectionPath = sectionPath(document.Title, headingStack)
		block.Order = len(blocks)
		blocks = append(blocks, block)
	}
	if len(blocks) == 0 {
		return ParsedDocument{}, fmt.Errorf("%w: no extractable blocks", ErrEmptyDocument)
	}
	document.Blocks = blocks
	return document, nil
}

func normalizeLine(value string) string {
	value = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, value)
	return strings.Join(strings.Fields(value), " ")
}

func normalizeTable(value string) string {
	lines := strings.Split(strings.ReplaceAll(value, "\r\n", "\n"), "\n")
	normalized := make([]string, 0, len(lines))
	for _, line := range lines {
		line = normalizeLine(line)
		if line != "" {
			normalized = append(normalized, line)
		}
	}
	return strings.Join(normalized, "\n")
}

func sectionPath(title string, headings []string) []string {
	result := make([]string, 0, len(headings)+1)
	result = append(result, title)
	for _, heading := range headings {
		if heading != "" && (len(result) == 0 || result[len(result)-1] != heading) {
			result = append(result, heading)
		}
	}
	return result
}
