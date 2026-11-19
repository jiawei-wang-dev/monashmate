package department

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

// RefundDemo is synthetic preview data. AmountMinor is an integer number of AUD cents.
type RefundDemo struct {
	UserID      string `json:"user_id"`
	Reference   string `json:"reference"`
	AmountMinor int64  `json:"amount_minor"`
	Currency    string `json:"currency"`
	Status      string `json:"status"`
	Scenario    string `json:"scenario"`
	SourceURL   string `json:"source_url"`
}
type DemoRefundReader struct{ records map[string]RefundDemo }

func LoadDemoRefundReader(path string) (*DemoRefundReader, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("refund preview data unavailable")
	}
	var records []RefundDemo
	if json.Unmarshal(data, &records) != nil {
		return nil, fmt.Errorf("invalid refund preview data")
	}
	r := &DemoRefundReader{records: map[string]RefundDemo{}}
	for _, record := range records {
		if record.UserID == "" || !strings.HasPrefix(record.Reference, "DEMO-") || record.AmountMinor <= 0 || record.Currency != "AUD" || record.Scenario == "" || record.SourceURL != "https://www.monash.edu/students/admin/fees/refunds-remission-credit/apply-refund" {
			return nil, fmt.Errorf("invalid refund preview record")
		}
		switch record.Status {
		case "pending", "processing", "paid", "declined":
		default:
			return nil, fmt.Errorf("invalid preview status")
		}
		if _, ok := r.records[record.UserID]; ok {
			return nil, fmt.Errorf("duplicate preview owner")
		}
		r.records[record.UserID] = record
	}
	return r, nil
}
func (r *DemoRefundReader) LatestRefundStatus(ctx context.Context, owner string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if record, ok := r.records[owner]; ok {
		return record.Status, nil
	}
	return "not_found", nil
}
func (r *DemoRefundReader) Record(owner string) (RefundDemo, bool) {
	record, ok := r.records[owner]
	return record, ok
}
