package campusgraph

import (
	"testing"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/evidence"
)

func TestCitationSourceDisplaysVerifiedProvenanceOnly(t *testing.T) {
	item := evidence.GovernedEvidence{RawEvidence: evidence.RawEvidence{SourceType: evidence.SourceRetrieval, Metadata: map[string]any{
		"source_url": "https://www.monash.edu/students", "reviewed_at": "2026-11-12",
		"campus_scope": "Australia", "authority": "Official university policy",
	}}}
	citation := citationFromEvidence("E1", item)
	if citation.SourceURL == "" || citation.ReviewedAt != "2026-11-12" || citation.CampusScope != "Australia" || citation.Authority == "" {
		t.Fatalf("valid metadata was lost: %#v", citation)
	}
	item.Metadata["source_url"] = "https://monash.edu.example.test/students"
	citation = citationFromEvidence("E1", item)
	if citation.SourceURL != "" || citation.ReviewedAt != "" || citation.CampusScope != "" || citation.Authority != "" {
		t.Fatalf("unverified provenance displayed: %#v", citation)
	}
}
