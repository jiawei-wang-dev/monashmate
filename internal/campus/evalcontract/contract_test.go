package evalcontract

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"slices"
	"testing"
)

func TestContractsMatchReviewedFixtureBytesAndCaseIDs(t *testing.T) {
	for gate, path := range map[string]string{"global_llm": "../../../testdata/eval/campus_release_v3.json", "external_reranker": "../../../testdata/eval/monash_english_preview_qa.json"} {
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

func TestV3PreservesEveryReviewedQueryExpectationAndScope(t *testing.T) {
	old, err := os.ReadFile("../../../testdata/eval/campus_release_v2.json")
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprintf("%x", sha256.Sum256(old)) != "ae6ab3e04806bbf1beb6d0122be454ffd5760bf93818aa3fbbd99632603fc943" {
		t.Fatal("historical v2 was changed")
	}
	current, err := os.ReadFile("../../../testdata/eval/campus_release_v3.json")
	if err != nil {
		t.Fatal(err)
	}
	var before, after []map[string]json.RawMessage
	if json.Unmarshal(old, &before) != nil || json.Unmarshal(current, &after) != nil || len(before) != 11 || len(after) != 11 {
		t.Fatal("incomplete reviewed suite")
	}
	for i := range before {
		for _, key := range []string{"id", "query", "principal", "expectations", "structured_input", "status", "policy", "as_of"} {
			var a, b any
			json.Unmarshal(before[i][key], &a)
			json.Unmarshal(after[i][key], &b)
			if !reflect.DeepEqual(a, b) {
				t.Fatalf("reviewed %s changed at case %d", key, i)
			}
		}
	}
}
