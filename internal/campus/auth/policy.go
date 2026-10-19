package auth

import (
	"fmt"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
)

type Permission string

const (
	PermissionReadCampusKnowledge       Permission = "read_campus_knowledge"
	PermissionManageDepartmentDocuments Permission = "manage_department_documents"
	PermissionCreateDepartment          Permission = "create_department"
	PermissionManageGlobalResources     Permission = "manage_global_resources"
)

func HasPermission(principal Principal, permission Permission) bool {
	switch principal.Role {
	case RoleStudent:
		return permission == PermissionReadCampusKnowledge
	case RoleDepartmentAdmin:
		return permission == PermissionReadCampusKnowledge || permission == PermissionManageDepartmentDocuments
	case RoleSystemAdmin:
		return true
	default:
		return false
	}
}

func IntersectDepartments(requested []fact.DepartmentID, permitted DepartmentScope) []fact.DepartmentID {
	requested = normalizeDepartments(requested)
	if len(requested) == 0 {
		return []fact.DepartmentID{}
	}
	if permitted.Global {
		return requested
	}
	effective := make([]fact.DepartmentID, 0, len(requested))
	for _, departmentID := range requested {
		if permitted.Contains(departmentID) {
			effective = append(effective, departmentID)
		}
	}
	return effective
}

func CanAccessDepartment(principal Principal, departmentID fact.DepartmentID) bool {
	if principal.Role == RoleSystemAdmin {
		return true
	}
	if principal.Role != RoleDepartmentAdmin {
		return false
	}
	return principal.DepartmentScope.Contains(departmentID)
}

func RequireDepartment(principal Principal, departmentID fact.DepartmentID) error {
	if !CanAccessDepartment(principal, departmentID) {
		return fmt.Errorf("%w: department access denied", ErrForbidden)
	}
	return nil
}

func OwnsResource(principal Principal, ownerUserID string) bool {
	return principal.UserID != "" && principal.UserID == ownerUserID
}

func CanManageGlobalResource(principal Principal) bool {
	return principal.Role == RoleSystemAdmin && principal.IsSystemAdmin
}
