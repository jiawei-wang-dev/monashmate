package fact

import (
	"encoding/json"
	"strings"
)

var legacyDepartmentKeys = map[string]DepartmentID{
	"dept_jwc":  DepartmentJWC,
	"dept_xsc":  DepartmentXSC,
	"dept_cwc":  DepartmentCWC,
	"dept_rsc":  DepartmentRSC,
	"dept_yjsy": DepartmentYJSY,
	"dept_zfxy": DepartmentZFXY,
	"dept_hqaq": DepartmentHQAQ,
}

func DepartmentServiceKey(id DepartmentID) string {
	for _, current := range legacyDepartmentKeys {
		if id == current {
			return string(current)
		}
	}
	return ""
}

// ResolveDepartmentKey maps public keys to the identity used in permission checks.
func ResolveDepartmentKey(value string) DepartmentID {
	value = strings.TrimSpace(value)
	if current, ok := legacyDepartmentKeys[value]; ok {
		return current
	}
	return DepartmentID(value)
}

func LegacyDepartmentKey(id DepartmentID) string {
	for legacy, current := range legacyDepartmentKeys {
		if id == current {
			return legacy
		}
	}
	return string(id)
}

func (id *DepartmentID) UnmarshalJSON(data []byte) error {
	var value string
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	*id = ResolveDepartmentKey(value)
	return nil
}
