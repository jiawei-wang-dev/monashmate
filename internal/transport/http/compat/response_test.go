package compat

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	campusauth "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
)

func TestDomainErrorUsesCompatibilityEnvelope(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tests := []struct {
		name   string
		err    error
		status int
	}{
		{name: "bad request", err: fact.ErrInvalidArgument, status: http.StatusBadRequest},
		{name: "unauthorized", err: campusauth.ErrInvalidSignature, status: http.StatusUnauthorized},
		{name: "forbidden", err: campusauth.ErrForbidden, status: http.StatusForbidden},
		{name: "not found", err: fact.ErrNotFound, status: http.StatusNotFound},
		{name: "conflict", err: fact.ErrConflict, status: http.StatusConflict},
		{name: "internal", err: errors.New("database details"), status: http.StatusInternalServerError},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			context, _ := gin.CreateTestContext(recorder)
			DomainError(context, test.err)
			if recorder.Code != test.status {
				t.Fatalf("status = %d, want %d", recorder.Code, test.status)
			}
			var envelope Envelope
			if err := json.NewDecoder(recorder.Body).Decode(&envelope); err != nil {
				t.Fatal(err)
			}
			if envelope.Code != test.status || envelope.Message == "" || envelope.Data != nil {
				t.Fatalf("envelope = %#v", envelope)
			}
			if envelope.Message == test.err.Error() {
				t.Fatal("internal error details leaked through compatibility response")
			}
		})
	}
}
