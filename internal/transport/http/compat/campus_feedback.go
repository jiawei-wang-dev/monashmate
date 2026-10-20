package compat

import (
	"errors"
	"strings"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/evidence"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/learning"
)

var ErrCampusFeedbackTraceBindingRequired = errors.New("campus feedback requires a server-resolved trace and response binding")

// CampusFeedbackRequest mirrors the frozen Phase 0 frontend payload. The
// client-provided query and answer are not authoritative; trace ownership and
// response identity must be resolved server-side before mapping.
type CampusFeedbackRequest struct {
	SessionID string `json:"session_id"`
	Query     string `json:"query"`
	Answer    string `json:"answer"`
	Signal    string `json:"signal"`
}

type CampusFeedbackBinding struct {
	TraceID     string
	ResponseID  string
	EvidenceIDs []evidence.EvidenceID
	ClaimIDs    []string
}

func MapCampusFeedback(request CampusFeedbackRequest, binding CampusFeedbackBinding) (learning.FeedbackInput, error) {
	if strings.TrimSpace(binding.TraceID) == "" || strings.TrimSpace(binding.ResponseID) == "" {
		return learning.FeedbackInput{}, ErrCampusFeedbackTraceBindingRequired
	}
	kind := learning.FeedbackType("")
	reason := learning.ReasonNone
	switch strings.ToLower(strings.TrimSpace(request.Signal)) {
	case "up":
		kind = learning.FeedbackHelpful
	case "down":
		kind, reason = learning.FeedbackNotHelpful, learning.ReasonOther
	default:
		return learning.FeedbackInput{}, learning.ErrInvalidArgument
	}
	return learning.FeedbackInput{TraceID: binding.TraceID, ResponseID: binding.ResponseID, Type: kind,
		Reason: reason, EvidenceIDs: append([]evidence.EvidenceID(nil), binding.EvidenceIDs...),
		ClaimIDs: append([]string(nil), binding.ClaimIDs...)}, nil
}
