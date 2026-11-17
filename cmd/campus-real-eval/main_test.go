package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/learning"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/readiness"
)

func TestReviewedSuiteRejectsModifiedOrPartialFixture(t *testing.T) {
	var cases []learning.ReplayCase
	if err := loadReviewed("../../testdata/eval/campus_release_v3.json", "global_llm", &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) != 11 {
		t.Fatalf("cases=%d", len(cases))
	}
	path := filepath.Join(t.TempDir(), "partial.json")
	if err := os.WriteFile(path, []byte(`[]`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := loadReviewed(path, "global_llm", &cases); err == nil {
		t.Fatal("changed dataset accepted")
	}
}
func TestBudgetCheckRequiresApprovedCapAndNonHaltedLedger(t *testing.T) {
	for _, body := range []string{`{"budget_micro_cny":5000000,"max_llm_requests":300,"halted":false}`, `{"budget_micro_cny":5000000,"max_llm_requests":300,"halted":true}`, `{"budget_micro_cny":10000000,"max_llm_requests":300}`, `{"budget_micro_cny":5000000,"max_llm_requests":301}`, `{"budget_micro_cny":5000000,"max_llm_requests":200}`} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(body)) }))
		err := budgetReady(server.URL)
		server.Close()
		if (err == nil) != (body == `{"budget_micro_cny":5000000,"max_llm_requests":300,"halted":false}`) {
			t.Fatalf("unexpected budget admission: %s %v", body, err)
		}
	}
}
func TestFailedModelCaseIsNotPromotedToPassedEvidence(t *testing.T) {
	evidence := readiness.ModelEvidence{}
	appendCase(&evidence, readiness.ModelCaseEvidence{ID: "timeout", Passed: false, ProviderCalls: 1, ProviderFailures: 1})
	if evidence.Passed != 0 || evidence.ProviderFailures != 1 || len(evidence.Cases) != 1 {
		t.Fatalf("failure omitted: %+v", evidence)
	}
}
