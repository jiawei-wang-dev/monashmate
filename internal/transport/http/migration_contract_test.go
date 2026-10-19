package httptransport

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestMonashMateCompatibilityContractFixtures(t *testing.T) {
	t.Parallel()

	root := migrationFixtureRoot(t)
	var inventory struct {
		ResponseEnvelope struct {
			RequiredFields []string `json:"required_fields"`
			SuccessCode    int      `json:"success_code"`
		} `json:"response_envelope"`
		Endpoints []struct {
			Method   string `json:"method"`
			Path     string `json:"path"`
			Request  string `json:"request"`
			Response string `json:"response"`
		} `json:"endpoints"`
	}
	readMigrationJSON(t, filepath.Join(root, "testdata", "contracts", "endpoints.json"), &inventory)

	if got, want := inventory.ResponseEnvelope.RequiredFields, []string{"code", "message", "data"}; !equalStrings(got, want) {
		t.Fatalf("response envelope fields = %v, want %v", got, want)
	}
	if inventory.ResponseEnvelope.SuccessCode != 0 {
		t.Fatalf("success code = %d, want 0", inventory.ResponseEnvelope.SuccessCode)
	}
	if got, want := len(inventory.Endpoints), 37; got != want {
		t.Fatalf("endpoint count = %d, want %d", got, want)
	}

	seen := make(map[string]struct{}, len(inventory.Endpoints))
	for _, endpoint := range inventory.Endpoints {
		key := endpoint.Method + " " + endpoint.Path
		if _, ok := seen[key]; ok {
			t.Fatalf("duplicate endpoint %s", key)
		}
		seen[key] = struct{}{}
		for _, fixture := range []string{endpoint.Request, endpoint.Response} {
			if fixture == "" {
				continue
			}
			path := filepath.Join(root, "testdata", "contracts", fixture)
			var value any
			readMigrationJSON(t, path, &value)
		}
		if endpoint.Response != "" {
			var response map[string]any
			readMigrationJSON(t, filepath.Join(root, "testdata", "contracts", endpoint.Response), &response)
			for _, field := range []string{"code", "message", "data"} {
				if _, ok := response[field]; !ok {
					t.Errorf("response fixture %q is missing envelope field %q", endpoint.Response, field)
				}
			}
		}
	}

	var chat map[string]any
	readMigrationJSON(t, filepath.Join(root, "testdata", "contracts", "chat_response.json"), &chat)
	data := requireObject(t, chat["data"], "chat response data")
	for _, field := range []string{
		"session_id", "answer", "citations", "dept_ids", "confidence",
		"intent_type", "verification", "retrieved_count", "route",
	} {
		if _, ok := data[field]; !ok {
			t.Errorf("chat response is missing %q", field)
		}
	}
	verification := requireObject(t, data["verification"], "chat verification")
	for _, field := range []string{"passed", "score", "issues"} {
		if _, ok := verification[field]; !ok {
			t.Errorf("chat verification is missing %q", field)
		}
	}
	route := requireObject(t, data["route"], "chat route")
	for _, field := range []string{"dept_ids", "dept_names", "matched_by", "confidence", "reasons"} {
		if _, ok := route[field]; !ok {
			t.Errorf("chat route is missing %q", field)
		}
	}
}

func TestMonashMateCampusAssetFixtures(t *testing.T) {
	t.Parallel()

	root := migrationFixtureRoot(t)
	var departments struct {
		Departments []struct {
			ID                      string `json:"id"`
			AssetStatus             string `json:"asset_status"`
			ControlledDocumentCount int    `json:"controlled_document_count"`
		} `json:"departments"`
	}
	readMigrationJSON(t, filepath.Join(root, "testdata", "campus", "departments.json"), &departments)
	if got, want := len(departments.Departments), 7; got != want {
		t.Fatalf("department count = %d, want %d", got, want)
	}
	departmentIDs := make(map[string]struct{}, len(departments.Departments))
	controlledDepartments := 0
	controlledDocumentCount := 0
	for _, department := range departments.Departments {
		if _, exists := departmentIDs[department.ID]; exists {
			t.Fatalf("duplicate department ID %q", department.ID)
		}
		departmentIDs[department.ID] = struct{}{}
		if department.AssetStatus == "controlled_samples" {
			controlledDepartments++
			controlledDocumentCount += department.ControlledDocumentCount
		}
	}
	if controlledDepartments != 2 || controlledDocumentCount != 7 {
		t.Fatalf("controlled departments/documents = %d/%d, want 2/7", controlledDepartments, controlledDocumentCount)
	}

	var manifest struct {
		Classification          string `json:"classification"`
		ProductionAuthoritative bool   `json:"production_authoritative"`
		Documents               []struct {
			DepartmentID string `json:"department_id"`
			Filename     string `json:"filename"`
			SHA256       string `json:"sha256"`
			SizeBytes    int64  `json:"size_bytes"`
		} `json:"documents"`
	}
	readMigrationJSON(t, filepath.Join(root, "testdata", "campus-documents", "manifest.json"), &manifest)
	if manifest.Classification != "controlled_sample_evaluation_asset" || manifest.ProductionAuthoritative {
		t.Fatalf("unsafe document classification: %#v", manifest)
	}
	if got, want := len(manifest.Documents), 7; got != want {
		t.Fatalf("controlled document count = %d, want %d", got, want)
	}
	filenames := make(map[string]struct{}, len(manifest.Documents))
	for _, document := range manifest.Documents {
		if _, ok := departmentIDs[document.DepartmentID]; !ok {
			t.Errorf("document %q has unknown department %q", document.Filename, document.DepartmentID)
		}
		if document.SizeBytes <= 0 {
			t.Errorf("document %q has invalid size %d", document.Filename, document.SizeBytes)
		}
		decoded, err := hex.DecodeString(document.SHA256)
		if err != nil || len(decoded) != sha256.Size {
			t.Errorf("document %q has invalid SHA-256 %q", document.Filename, document.SHA256)
		}
		if _, exists := filenames[document.Filename]; exists {
			t.Fatalf("duplicate controlled filename %q", document.Filename)
		}
		filenames[document.Filename] = struct{}{}
	}

	qaPath := filepath.Join(root, "testdata", "eval", "real_document_qa.json")
	qaBytes, err := os.ReadFile(qaPath)
	if err != nil {
		t.Fatalf("read %s: %v", qaPath, err)
	}
	if got, want := fmt.Sprintf("%x", sha256.Sum256(qaBytes)), "0888a0fcf37d0086164c9a4f56ed502e3120e3f5abc4ac457ef863f3c21baeb5"; got != want {
		t.Fatalf("QA fixture SHA-256 = %s, want %s", got, want)
	}
	var cases []struct {
		ID            string   `json:"id"`
		DepartmentID  string   `json:"dept_id"`
		RelevantFiles []string `json:"relevant_files"`
	}
	if err := json.Unmarshal(qaBytes, &cases); err != nil {
		t.Fatalf("decode %s: %v", qaPath, err)
	}
	if got, want := len(cases), 10; got != want {
		t.Fatalf("QA case count = %d, want %d", got, want)
	}
	coverage := make(map[string]int)
	qaFiles := make(map[string]struct{})
	for _, testCase := range cases {
		coverage[testCase.DepartmentID]++
		for _, filename := range testCase.RelevantFiles {
			qaFiles[filename] = struct{}{}
			if _, ok := filenames[filename]; !ok {
				t.Errorf("QA case %q references uncontrolled file %q", testCase.ID, filename)
			}
		}
	}
	if coverage["dept_zfxy"] != 6 || coverage["dept_hqaq"] != 4 || len(coverage) != 2 {
		t.Fatalf("QA department coverage = %v, want dept_zfxy:6 and dept_hqaq:4", coverage)
	}
	if got, want := len(qaFiles), len(filenames); got != want {
		t.Fatalf("QA source-document coverage = %d, want %d", got, want)
	}
}

func migrationFixtureRoot(t *testing.T) string {
	t.Helper()
	_, filename, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve migration contract test location")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(filename), "..", "..", ".."))
}

func readMigrationJSON(t *testing.T, path string, destination any) {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if err := json.Unmarshal(content, destination); err != nil {
		t.Fatalf("decode %s: %v", path, err)
	}
}

func requireObject(t *testing.T, value any, name string) map[string]any {
	t.Helper()
	object, ok := value.(map[string]any)
	if !ok {
		t.Fatalf("%s is %T, want object", name, value)
	}
	return object
}

func equalStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}
