package fact

import "strings"

var departmentServiceKeys = map[DepartmentID]string{
	DepartmentJWC:  "academic-affairs",
	DepartmentXSC:  "student-support",
	DepartmentCWC:  "student-finance",
	DepartmentRSC:  "human-resources",
	DepartmentYJSY: "graduate-research",
	DepartmentZFXY: "monash-abroad",
	DepartmentHQAQ: "campus-safety-and-accommodation",
}

func DepartmentServiceKey(id DepartmentID) string {
	return departmentServiceKeys[id]
}

// ResolveDepartmentKey maps public keys to the identity used in permission checks.
func ResolveDepartmentKey(value string) DepartmentID {
	value = strings.TrimSpace(value)
	for id, key := range departmentServiceKeys {
		if value == key {
			return id
		}
	}
	return DepartmentID(value)
}
