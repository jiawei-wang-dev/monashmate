package department

import (
	"context"
	"testing"
)

func TestRefundPreviewUsesAUDAndSeparatesOwners(t *testing.T) {
	r, err := LoadDemoRefundReader("../../../testdata/refund-preview/refunds.json")
	if err != nil {
		t.Fatal(err)
	}
	for owner, want := range map[string]string{"preview_student": "processing", "preview_refund_pending": "pending", "preview_refund_paid": "paid", "unrelated": "not_found"} {
		status, err := r.LatestRefundStatus(context.Background(), owner)
		if err != nil || status != want {
			t.Fatalf("owner=%s status=%s err=%v", owner, status, err)
		}
	}
	record, ok := r.Record("preview_student")
	if !ok || record.Currency != "AUD" || record.AmountMinor != 125000 {
		t.Fatal("incorrect AUD preview amount")
	}
}
