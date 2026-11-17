// Package evalcontract pins the reviewed datasets used for model release evidence.
package evalcontract

import "strings"

const EvaluatorVersion = "campus-controlled-v3"

type Contract struct {
	Name, Version, DatasetSHA256 string
	CaseIDs, ProviderRequiredIDs []string
}

func ForGate(gate string) (Contract, bool) {
	switch gate {
	case "department_llm", "global_llm":
		return Contract{Name: "campus-release-v3", Version: "v3", DatasetSHA256: "08327358c12566ca1cd6d10d0f23173c8fff99ca542db9ed7859fbaf73983645", CaseIDs: strings.Fields("release-v2-transcript release-v2-library release-v2-refund release-v2-payslip release-v2-modules release-v2-exchange release-v2-maintenance release-v2-follow-up-transcript release-v2-cross-department release-v2-clarification release-v2-permission-denied"), ProviderRequiredIDs: strings.Fields("release-v2-transcript release-v2-library release-v2-refund release-v2-payslip release-v2-modules release-v2-exchange release-v2-maintenance release-v2-follow-up-transcript release-v2-cross-department")}, true
	case "external_reranker":
		return Contract{Name: "campus-english-reranker-v1", Version: "v1", DatasetSHA256: "953b575a7a7d7ff89c8686f155b5d8c962506d8bb092e0acd31d6073d67951b6", CaseIDs: strings.Fields("transcript library refund payslip modules exchange maintenance"), ProviderRequiredIDs: strings.Fields("transcript library refund payslip modules exchange maintenance")}, true
	default:
		return Contract{}, false
	}
}
