package evidence

import "testing"

func TestStableIDAndDisplayCitationIdentityAreSeparate(t *testing.T) {
	first := StableID("EV", "retrieval", "version-1", "chunk-1")
	second := StableID("EV", "retrieval", "version-1", "chunk-1")
	different := StableID("EV", "retrieval", "version-2", "chunk-1")
	if first != second || first == different || len(first) != 35 {
		t.Fatalf("stable IDs = %q %q %q", first, second, different)
	}
	mapping := DisplayCitationMap([]string{different, first, different})
	if mapping["E1"] != different || mapping["E2"] != first || len(mapping) != 2 {
		t.Fatalf("display mapping = %#v", mapping)
	}
}

func TestValidateReferencesRejectsFakeAndReportsDuplicates(t *testing.T) {
	result := ValidateReferences([]string{"EV-real", "EV-fake", "EV-real", ""}, map[string]struct{}{"EV-real": {}})
	if len(result.Valid) != 1 || result.Valid[0] != "EV-real" || len(result.Invalid) != 2 || len(result.Duplicates) != 1 {
		t.Fatalf("validation = %#v", result)
	}
}
