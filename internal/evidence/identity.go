package evidence

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// StableID builds a deterministic identity from a namespace and authoritative
// identity parts. Length-prefixed separators prevent ambiguous concatenation.
func StableID(prefix, namespace string, parts ...string) string {
	hash := sha256.New()
	writePart := func(value string) {
		value = strings.TrimSpace(value)
		hash.Write([]byte{byte(len(value) >> 24), byte(len(value) >> 16), byte(len(value) >> 8), byte(len(value))})
		hash.Write([]byte(value))
	}
	writePart(namespace)
	for _, part := range parts {
		writePart(part)
	}
	digest := hash.Sum(nil)
	return strings.TrimSpace(prefix) + "-" + hex.EncodeToString(digest[:16])
}

type ReferenceValidation struct {
	Valid      []string `json:"valid"`
	Invalid    []string `json:"invalid"`
	Duplicates []string `json:"duplicates"`
}

// ValidateReferences deterministically checks references against an allowlist
// and keeps the first valid occurrence in caller order.
func ValidateReferences(values []string, allowed map[string]struct{}) ReferenceValidation {
	result := ReferenceValidation{Valid: []string{}, Invalid: []string{}, Duplicates: []string{}}
	seen := make(map[string]struct{}, len(values))
	for _, raw := range values {
		value := strings.TrimSpace(raw)
		if value == "" {
			result.Invalid = append(result.Invalid, value)
			continue
		}
		if _, exists := seen[value]; exists {
			result.Duplicates = append(result.Duplicates, value)
			continue
		}
		seen[value] = struct{}{}
		if _, ok := allowed[value]; !ok {
			result.Invalid = append(result.Invalid, value)
			continue
		}
		result.Valid = append(result.Valid, value)
	}
	return result
}

// DisplayCitationMap assigns response-local E1/E2 labels in first-seen order.
// Stable IDs remain the durable identity stored by trace, feedback, and replay.
func DisplayCitationMap(values []string) map[string]string {
	result := make(map[string]string, len(values))
	seen := make(map[string]struct{}, len(values))
	next := 1
	for _, raw := range values {
		value := strings.TrimSpace(raw)
		if value == "" {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		result["E"+itoa(next)] = value
		next++
	}
	return result
}

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	buffer := make([]byte, 0, 8)
	for value > 0 {
		buffer = append(buffer, byte('0'+value%10))
		value /= 10
	}
	for left, right := 0, len(buffer)-1; left < right; left, right = left+1, right-1 {
		buffer[left], buffer[right] = buffer[right], buffer[left]
	}
	return string(buffer)
}
