package context

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/evidence"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/memory"
	metrics "github.com/jiawei-wang-dev/WatchOps-Lite/internal/observability/metrics"
)

var ErrInvalidArgument = errors.New("invalid campus context argument")

type Assembler struct{ config Config }

func NewAssembler(config Config) (*Assembler, error) {
	if config.MaxCharacters <= 0 || config.SingleItemMaxRunes <= 0 || config.SingleItemMaxRunes > config.MaxCharacters {
		return nil, fmt.Errorf("%w: positive context and item budgets are required", ErrInvalidArgument)
	}
	return &Assembler{config: config}, nil
}

func (a *Assembler) Build(input Input) (Bundle, error) {
	started := time.Now()
	if strings.TrimSpace(input.CurrentQuery) == "" || len(input.HardRules) == 0 {
		return Bundle{}, fmt.Errorf("%w: hard rules and current query are required", ErrInvalidArgument)
	}
	bundle := Bundle{Slots: cloneMap(input.CurrentSlots), Coverage: input.EvidenceReport.Coverage,
		Trace: Trace{PriorityOrder: []string{"hard_rule", "current_input", "evidence", "skill", "session", "episodic", "user_memory", "organization_memory"},
			FilteredReasons: map[string]string{}, TrimmedByType: map[string]int{}, BuiltAt: time.Now().UTC(),
			CoverageComplete: input.EvidenceReport.Coverage.Complete,
			CoverageMissing:  append([]string(nil), input.EvidenceReport.Coverage.Missing...),
			Degraded:         len(input.OptionalFailures) > 0, DegradedReasons: append([]string(nil), input.OptionalFailures...)}}
	for _, rule := range append(append([]string(nil), input.HardRules...), input.SecurityScope...) {
		bundle.Rules = append(bundle.Rules, requiredItem(rule, PriorityHardRule, "trusted_rule"))
	}
	bundle.Query = requiredItem(input.CurrentQuery, PriorityCurrentInput, "current_query")
	used := sectionSize(bundle.Rules) + runeLen(bundle.Query.Content) + mapSize(bundle.Slots)
	bundle.Trace.InputCharacters = used + evidenceInputSize(input.EvidenceReport) + memoryInputSize(input.Memories)

	for _, governed := range input.EvidenceReport.ValidEvidence {
		if _, allowed := input.EvidenceReport.CitationAllowlist[governed.ID]; !allowed {
			continue
		}
		item := Item{ID: string(governed.ID), Content: governed.Content, Priority: PriorityEvidence,
			SourceType: "verified_evidence", DepartmentID: string(governed.DepartmentID),
			Metadata: map[string]string{"version_id": governed.VersionID, "chunk_id": governed.ChunkID}}
		if !a.appendBudgeted(&bundle.Evidence, item, &used, &bundle.Trace, "evidence") {
			continue
		}
		bundle.Trace.EvidenceIDs = append(bundle.Trace.EvidenceIDs, governed.ID)
	}
	for index, value := range input.SkillInstructions {
		a.appendBudgeted(&bundle.Skills, Item{ID: fmt.Sprintf("skill-%d", index+1), Content: value,
			Priority: PrioritySkill, SourceType: "trusted_skill"}, &used, &bundle.Trace, "skill")
	}
	if input.SessionFocus != nil {
		sessionView := map[string]any{"intent": input.SessionFocus.CurrentIntent,
			"pending_clarification":   input.SessionFocus.PendingClarification,
			"active_requirement_keys": input.SessionFocus.ActiveRequirementKeys, "entities": input.SessionFocus.CurrentEntities}
		sessionSlots := cloneMap(input.SessionFocus.Slots)
		for key := range input.CurrentSlots {
			delete(sessionSlots, key)
		}
		sessionView["previous_slots"] = sessionSlots
		encoded, _ := json.Marshal(sessionView)
		if a.appendBudgeted(&bundle.Session, Item{ID: input.SessionFocus.SessionID, Content: string(encoded),
			Priority: PrioritySession, SourceType: "session_context", NonAuthoritative: true}, &used, &bundle.Trace, "session") {
			bundle.Trace.SessionFieldsUsed = []string{"intent", "pending_clarification", "active_requirement_keys", "entities", "previous_slots"}
		}
	}
	blockedKeys := make(map[string]struct{})
	for _, key := range input.ProtectedKeys {
		blockedKeys[strings.TrimSpace(key)] = struct{}{}
	}
	for _, governed := range input.EvidenceReport.ValidEvidence {
		for _, key := range governed.RequirementKeys {
			blockedKeys[key] = struct{}{}
		}
	}
	sorted := append([]memory.Candidate(nil), input.Memories...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].Type != sorted[j].Type {
			return memoryPriority(sorted[i].Type) < memoryPriority(sorted[j].Type)
		}
		if sorted[i].Importance != sorted[j].Importance {
			return sorted[i].Importance > sorted[j].Importance
		}
		return sorted[i].ID < sorted[j].ID
	})
	for _, candidate := range sorted {
		if !candidate.Valid || candidate.Stale {
			bundle.Trace.FilteredReasons[candidate.ID] = "stale_or_invalid"
			continue
		}
		if conflicts(candidate.Keys, blockedKeys) {
			bundle.Trace.FilteredReasons[candidate.ID] = "conflicts_with_higher_priority_context"
			continue
		}
		item := Item{ID: candidate.ID, Content: candidate.Content, Priority: memoryPriority(candidate.Type),
			SourceType: string(candidate.Type) + "_memory_data", DepartmentID: string(candidate.DepartmentID),
			NonAuthoritative: true, Metadata: map[string]string{"provenance": string(candidate.Provenance.Type)}}
		var target *[]Item
		switch candidate.Type {
		case memory.TypeEpisodic:
			target = &bundle.EpisodicMemory
		case memory.TypeUser:
			target = &bundle.UserMemory
		case memory.TypeOrganization:
			target = &bundle.OrganizationMemory
		default:
			bundle.Trace.FilteredReasons[candidate.ID] = "unsupported_memory_type"
			continue
		}
		if a.appendBudgeted(target, item, &used, &bundle.Trace, string(candidate.Type)) {
			bundle.Trace.MemoryIDsUsed = append(bundle.Trace.MemoryIDsUsed, candidate.ID)
			bundle.Trace.MemoryTypesUsed = append(bundle.Trace.MemoryTypesUsed, candidate.Type)
		}
	}
	bundle.Trace.OutputCharacters = used
	bundle.Trace.RequiredOverBudget = sectionSize(bundle.Rules)+runeLen(bundle.Query.Content)+mapSize(bundle.Slots) > a.config.MaxCharacters
	metrics.ObserveCampusContext(bundle.Trace.InputCharacters, bundle.Trace.OutputCharacters,
		bundle.Trace.TrimmedByType, bundle.Trace.Degraded, time.Since(started))
	return bundle, nil
}

func (a *Assembler) appendBudgeted(target *[]Item, item Item, used *int, trace *Trace, section string) bool {
	item.Content = strings.TrimSpace(item.Content)
	if item.Content == "" {
		return false
	}
	runes := []rune(item.Content)
	if len(runes) > a.config.SingleItemMaxRunes {
		item.Content = string(runes[:a.config.SingleItemMaxRunes])
		item.Truncated = true
		runes = runes[:a.config.SingleItemMaxRunes]
	}
	if *used+len(runes) > a.config.MaxCharacters {
		trace.TrimmedByType[section]++
		return false
	}
	*used += len(runes)
	*target = append(*target, item)
	return true
}

func requiredItem(content string, priority int, source string) Item {
	return Item{Content: strings.TrimSpace(content), Priority: priority, SourceType: source}
}

func memoryPriority(kind memory.Type) int {
	switch kind {
	case memory.TypeEpisodic:
		return PriorityEpisodic
	case memory.TypeUser:
		return PriorityUserMemory
	default:
		return PriorityOrganization
	}
}

func conflicts(keys []string, blocked map[string]struct{}) bool {
	for _, key := range keys {
		if _, ok := blocked[key]; ok {
			return true
		}
	}
	return false
}

func cloneMap(source map[string]string) map[string]string {
	result := make(map[string]string, len(source))
	for key, value := range source {
		result[key] = value
	}
	return result
}

func runeLen(value string) int { return utf8.RuneCountInString(value) }

func sectionSize(values []Item) int {
	total := 0
	for _, value := range values {
		total += runeLen(value.Content)
	}
	return total
}

func mapSize(values map[string]string) int {
	total := 0
	for key, value := range values {
		total += runeLen(key) + runeLen(value)
	}
	return total
}

func evidenceInputSize(report evidence.EvidenceReport) int {
	total := 0
	for _, item := range report.ValidEvidence {
		total += runeLen(item.Content)
	}
	return total
}

func memoryInputSize(values []memory.Candidate) int {
	total := 0
	for _, item := range values {
		total += runeLen(item.Content)
	}
	return total
}
