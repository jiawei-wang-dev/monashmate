package campusgraph

import (
	"strings"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/document/sourceinfo"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/evidence"
)

// citationSource displays provenance from validated retrieval evidence only.
func citationSource(item evidence.GovernedEvidence) sourceinfo.Info {
	if item.SourceType != evidence.SourceRetrieval {
		return sourceinfo.Info{}
	}
	info := sourceinfo.Read(item.Content)
	if raw, ok := item.Metadata["source_url"].(string); ok {
		if url := sourceinfo.MonashURL(raw); url != "" {
			info.URL = url
		}
	}
	if info.URL == "" {
		return sourceinfo.Info{}
	}
	if date, ok := item.Metadata["reviewed_at"].(string); ok {
		if _, err := time.Parse(time.DateOnly, date); err == nil {
			info.ReviewedAt = date
		}
	}
	if scope, ok := item.Metadata["campus_scope"].(string); ok && strings.TrimSpace(scope) != "" {
		info.CampusScope = strings.TrimSpace(scope)
	}
	if authority, ok := item.Metadata["authority"].(string); ok {
		info.Authority = strings.TrimSpace(authority)
	}
	return info
}
