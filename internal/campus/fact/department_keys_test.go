package fact

import "testing"

func TestDepartmentServiceKeysRoundTrip(t *testing.T) {
	seen := map[string]bool{}
	for _, department := range FrozenDepartments() {
		key := DepartmentServiceKey(department.ID)
		if key == "" || seen[key] || ResolveDepartmentKey(key) != department.ID {
			t.Fatalf("invalid service key %q for %s", key, department.ID)
		}
		seen[key] = true
		if ResolveDepartmentKey(LegacyDepartmentKey(department.ID)) != department.ID {
			t.Fatalf("legacy department ID no longer resolves: %s", department.ID)
		}
	}
	if got := ResolveDepartmentKey("dept_custom"); got != "dept_custom" {
		t.Fatalf("custom department changed to %q", got)
	}
}
