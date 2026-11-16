package evalcontract

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"testing"
)

func TestContractsMatchReviewedFixtureBytesAndCaseIDs(t *testing.T) {
	for gate, path := range map[string]string{"global_llm": "../../../testdata/eval/campus_release_v2.json", "external_reranker": "../../../testdata/eval/monash_english_preview_qa.json"} {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		c, _ := ForGate(gate)
		if fmt.Sprintf("%x", sha256.Sum256(data)) != c.DatasetSHA256 {
			t.Fatal("reviewed fixture changed without a new evaluation contract")
		}
		var cases []struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(data, &cases); err != nil {
			t.Fatal(err)
		}
		ids := []string{}
		for _, v := range cases {
			ids = append(ids, v.ID)
		}
		if !slices.Equal(c.CaseIDs, ids) {
			t.Fatal("case identity mismatch")
		}
	}
}
