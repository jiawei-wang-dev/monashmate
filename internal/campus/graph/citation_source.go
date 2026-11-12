package campusgraph

import (
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/document/sourceinfo"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/evidence"
)

// citationSourceURL accepts official Monash links from validated retrieval evidence.
func citationSourceURL(item evidence.GovernedEvidence) string {
	if item.SourceType != evidence.SourceRetrieval {
		return ""
	}
	raw, _ := item.Metadata["source_url"].(string)
	if validated := sourceinfo.MonashURL(raw); validated != "" {
		return validated
	}
	return sourceinfo.Read(item.Content).URL
}
