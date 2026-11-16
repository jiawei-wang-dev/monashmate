package learning

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	graph "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/graph"
)

const (
	ReleaseSuite        = "campus-release-v2"
	ReleaseSuiteVersion = "v2"
)

// ValidateReleaseCases rejects incomplete suites before any model work starts.
func ValidateReleaseCases(cases []ReplayCase) error {
	departments := map[string]bool{}
	var followUp, crossDepartment, abstention, denied bool
	if len(cases) > 30 {
		return fmt.Errorf("%w: release suite exceeds 30 cases", ErrInvalidArgument)
	}
	seen := map[string]bool{}
	for _, item := range cases {
		if !strings.HasPrefix(item.ID, "release-v2-") || len(item.ID) > 64 || seen[item.ID] ||
			strings.TrimSpace(item.Query) == "" || item.AsOf.IsZero() || item.Principal.UserID == "" ||
			!item.Principal.Role.Valid() || item.Principal.IsSystemAdmin || item.Principal.Role == auth.RoleSystemAdmin {
			return fmt.Errorf("%w: invalid release case ID, query, time, or non-admin principal", ErrInvalidArgument)
		}
		seen[item.ID] = true
		expect := item.Expectations
		if item.Status != ReplayApproved || item.Policy != ReplayCurrentPolicy || expect.Outcome == "" {
			return fmt.Errorf("%w: release cases require approved current-policy expectations", ErrInvalidArgument)
		}
		switch expect.Outcome {
		case graph.OutcomeAnswered:
			if len(expect.Departments) == 0 || len(expect.DocumentIDs)+len(expect.DocumentTitles) == 0 || expect.Verification != graph.VerificationPass || len(expect.RequiredFacts) == 0 {
				return fmt.Errorf("%w: answered release cases require departments, source documents and passing verification", ErrInvalidArgument)
			}
			if len(expect.Departments) == 1 {
				departments[fact.DepartmentServiceKey(expect.Departments[0])] = true
			}
			followUp = followUp || (item.SessionFocus != nil && len(item.SessionFocus.CurrentDepartmentScope) > 0 && len(item.StructuredInput.RequestedDepartments) == 0)
			crossDepartment = crossDepartment || len(expect.Departments) > 1
		case graph.OutcomeClarification, graph.OutcomeFallback, graph.OutcomeLimited:
			if expect.PermissionDenied {
				if item.Principal.IsSystemAdmin || len(item.StructuredInput.RequestedDepartments) != 1 ||
					item.Principal.DepartmentScope.Contains(item.StructuredInput.RequestedDepartments[0]) {
					return fmt.Errorf("%w: invalid permission denial fixture", ErrInvalidArgument)
				}
				denied = true
			} else {
				abstention = true
			}
		}
	}
	for _, department := range fact.FrozenDepartments() {
		if !departments[fact.DepartmentServiceKey(department.ID)] {
			return fmt.Errorf("%w: release suite is missing an answered case for %s", ErrInvalidArgument, department.ID)
		}
	}
	if !followUp || !crossDepartment || !abstention || !denied {
		return fmt.Errorf("%w: release suite requires a follow-up, cross-department answer, abstention, and permission denial", ErrInvalidArgument)
	}
	return nil
}

func ReleaseEligible(run RegressionRun) bool {
	return run.SuiteName == ReleaseSuite && run.SuiteVersion == ReleaseSuiteVersion &&
		run.Status == "completed" && run.Passed && run.Regressions == 0 && run.Improvements > 0 &&
		run.Policy.RequireCandidatePass && run.Metrics["candidate_pass_rate"] == 1 &&
		run.Metrics["release_suite_validated"] == 1
}

// InstallReleaseSuite inserts a reviewed v2 suite atomically. It never
// overwrites an existing case or permits editing the suite via the workbench.
func InstallReleaseSuite(ctx context.Context, db *sql.DB, cases []ReplayCase) error {
	if err := ValidateReleaseCases(cases); err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := time.Now().UTC()
	for _, item := range cases {
		item = sanitizeReplayCase(item)
		item.StructuredInput.Metadata = redactMetadata(item.StructuredInput.Metadata)
		_, err := tx.ExecContext(ctx, `INSERT INTO campus_replay_cases
			(id,suite_name,status,replay_policy,input_query,structured_input,principal_snapshot,
			session_snapshot,memory_snapshot,as_of,expectations,created_at,updated_at)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`, item.ID, ReleaseSuite, item.Status, item.Policy, item.Query,
			jsonBytes(item.StructuredInput), jsonBytes(item.Principal), jsonBytes(item.SessionFocus),
			jsonBytes(item.MemorySnapshot), item.AsOf, jsonBytes(item.Expectations), now, now)
		if err != nil {
			return wrapStoreError(err, "install release suite")
		}
	}
	return tx.Commit()
}
