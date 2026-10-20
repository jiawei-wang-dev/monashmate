package session

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
)

var (
	ErrInvalidArgument = errors.New("invalid campus session argument")
	ErrNotFound        = errors.New("campus session focus not found")
	ErrVersionConflict = errors.New("campus session focus version conflict")
	ErrUnavailable     = errors.New("campus session store unavailable")
	ErrCorrupt         = errors.New("campus session focus corrupt")
)

type Focus struct {
	SessionID              string              `json:"session_id"`
	UserID                 string              `json:"user_id"`
	CurrentIntent          string              `json:"current_intent,omitempty"`
	CurrentDepartmentScope []fact.DepartmentID `json:"current_department_scope,omitempty"`
	Slots                  map[string]string   `json:"slots,omitempty"`
	PendingClarification   string              `json:"pending_clarification,omitempty"`
	ActiveRequirementKeys  []string            `json:"active_requirement_keys,omitempty"`
	CurrentEntities        map[string]string   `json:"current_entities,omitempty"`
	LastUpdatedAt          time.Time           `json:"last_updated_at"`
	Version                int64               `json:"version"`
	Metadata               map[string]string   `json:"metadata,omitempty"`
}

type Patch struct {
	CurrentIntent          *string
	CurrentDepartmentScope []fact.DepartmentID
	Slots                  map[string]string
	PendingClarification   *string
	ActiveRequirementKeys  []string
	CurrentEntities        map[string]string
	Metadata               map[string]string
}

func Empty(sessionID, userID string) Focus {
	return Focus{SessionID: strings.TrimSpace(sessionID), UserID: strings.TrimSpace(userID),
		Slots: map[string]string{}, CurrentEntities: map[string]string{}, Metadata: map[string]string{},
		CurrentDepartmentScope: []fact.DepartmentID{}, ActiveRequirementKeys: []string{}}
}

func (f Focus) Validate() error {
	if strings.TrimSpace(f.SessionID) == "" || len(f.SessionID) > 128 || strings.TrimSpace(f.UserID) == "" || len(f.UserID) > 64 {
		return fmt.Errorf("%w: session and user IDs are required", ErrInvalidArgument)
	}
	if f.Version < 0 {
		return fmt.Errorf("%w: version must not be negative", ErrInvalidArgument)
	}
	return nil
}

// Merge applies structured command input and then current explicit input.
// Ownership and authorization fields are deliberately absent from Patch.
func Merge(stored Focus, structured, explicit Patch) Focus {
	result := cloneFocus(stored)
	applyPatch(&result, structured)
	applyPatch(&result, explicit)
	return result
}

func applyPatch(target *Focus, patch Patch) {
	if patch.CurrentIntent != nil {
		target.CurrentIntent = strings.TrimSpace(*patch.CurrentIntent)
	}
	if patch.CurrentDepartmentScope != nil {
		target.CurrentDepartmentScope = normalizeDepartments(patch.CurrentDepartmentScope)
	}
	mergeMap(target.Slots, patch.Slots)
	if patch.PendingClarification != nil {
		target.PendingClarification = strings.TrimSpace(*patch.PendingClarification)
	}
	if patch.ActiveRequirementKeys != nil {
		target.ActiveRequirementKeys = unique(patch.ActiveRequirementKeys)
	}
	mergeMap(target.CurrentEntities, patch.CurrentEntities)
	mergeMap(target.Metadata, patch.Metadata)
}

func cloneFocus(source Focus) Focus {
	result := source
	result.CurrentDepartmentScope = append([]fact.DepartmentID(nil), source.CurrentDepartmentScope...)
	result.ActiveRequirementKeys = append([]string(nil), source.ActiveRequirementKeys...)
	result.Slots = cloneMap(source.Slots)
	result.CurrentEntities = cloneMap(source.CurrentEntities)
	result.Metadata = cloneMap(source.Metadata)
	return result
}

func mergeMap(target, source map[string]string) {
	for key, value := range source {
		key = strings.TrimSpace(key)
		if key != "" {
			target[key] = strings.TrimSpace(value)
		}
	}
}

func cloneMap(source map[string]string) map[string]string {
	result := make(map[string]string, len(source))
	for key, value := range source {
		result[key] = value
	}
	return result
}

func normalizeDepartments(values []fact.DepartmentID) []fact.DepartmentID {
	seen := map[fact.DepartmentID]struct{}{}
	result := make([]fact.DepartmentID, 0, len(values))
	for _, value := range values {
		if strings.TrimSpace(string(value)) == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	sort.Slice(result, func(i, j int) bool { return result[i] < result[j] })
	return result
}

func unique(values []string) []string {
	seen := map[string]struct{}{}
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}
