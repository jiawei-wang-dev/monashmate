package context

import (
	"encoding/json"
	"fmt"
	"strings"
)

func Render(bundle Bundle) string {
	var builder strings.Builder
	writeSection := func(title string, value any) {
		encoded, _ := json.Marshal(value)
		builder.WriteString("## " + title + "\n")
		builder.Write(encoded)
		builder.WriteString("\n")
	}
	writeSection("TRUSTED HARD RULES AND SECURITY SCOPE", bundle.Rules)
	writeSection("CURRENT EXPLICIT QUERY", bundle.Query)
	writeSection("CURRENT STRUCTURED SLOTS", bundle.Slots)
	writeSection("VERIFIED EVIDENCE (stable EV IDs)", bundle.Evidence)
	writeSection("COVERAGE STATUS", bundle.Coverage)
	writeSection("TRUSTED SKILL INSTRUCTIONS", bundle.Skills)
	writeSection("SESSION CONTEXT (NON-AUTHORITATIVE DATA)", bundle.Session)
	writeSection("HISTORICAL EPISODIC MEMORY (NON-AUTHORITATIVE DATA)", bundle.EpisodicMemory)
	writeSection("USER PREFERENCES (NON-AUTHORITATIVE DATA)", bundle.UserMemory)
	writeSection("ORGANIZATION BACKGROUND (NON-AUTHORITATIVE DATA)", bundle.OrganizationMemory)
	if bundle.Trace.Degraded {
		writeSection("OPTIONAL CONTEXT DEGRADED", fmt.Sprintf("%v", bundle.Trace.DegradedReasons))
	}
	return builder.String()
}
