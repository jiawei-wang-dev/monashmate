package learning

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	graph "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/graph"
)

type memoryStore struct {
	mu          sync.Mutex
	traces      map[string]BusinessTrace
	events      map[string][]TraceEvent
	feedback    map[string]Feedback
	attribution map[string][]Attribution
	candidates  map[string]StrategyCandidate
	replays     map[string]ReplayCase
	runs        map[string]RegressionRun
	results     map[string][]RegressionResult
}

func newMemoryStore() *memoryStore {
	return &memoryStore{traces: map[string]BusinessTrace{}, events: map[string][]TraceEvent{}, feedback: map[string]Feedback{},
		attribution: map[string][]Attribution{}, candidates: map[string]StrategyCandidate{}, replays: map[string]ReplayCase{},
		runs: map[string]RegressionRun{}, results: map[string][]RegressionResult{}}
}
func (s *memoryStore) CreateTrace(_ context.Context, value graph.BusinessTraceStart) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.traces[value.TraceID] = BusinessTrace{Start: value, Status: "running"}
	payload, _ := json.Marshal(map[string]any{"mode": value.Mode})
	s.events[value.TraceID] = append(s.events[value.TraceID], TraceEvent{TraceID: value.TraceID, Sequence: 1,
		Type: graph.EventTraceStarted, OccurredAt: value.StartedAt, Outcome: "running", Payload: payload})
	return nil
}
func (s *memoryStore) AppendTraceEvent(_ context.Context, id string, value graph.BusinessTraceEvent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	encoded, _ := json.Marshal(value.Payload)
	s.events[id] = append(s.events[id], TraceEvent{TraceID: id, Sequence: len(s.events[id]) + 1, Type: value.Type, OccurredAt: value.Timestamp, DepartmentID: value.DepartmentID, Outcome: value.Outcome, Payload: encoded})
	return nil
}
func (s *memoryStore) CompleteTrace(_ context.Context, id string, value graph.BusinessTraceCompletion) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	trace, ok := s.traces[id]
	if !ok {
		return ErrNotFound
	}
	trace.Status, trace.Outcome, trace.ErrorCode, trace.Snapshot = value.Status, value.Outcome, value.ErrorCode, value.Snapshot
	trace.CompletedAt = &value.CompletedAt
	s.traces[id] = trace
	return nil
}
func (s *memoryStore) GetTrace(_ context.Context, id string) (BusinessTrace, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.traces[id]
	if !ok {
		return BusinessTrace{}, ErrNotFound
	}
	return v, nil
}
func (s *memoryStore) FindLatestTraceBySession(_ context.Context, userID, sessionID, query string) (BusinessTrace, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, value := range s.traces {
		if value.Start.UserID == userID && value.Start.SessionID == sessionID && value.Start.Query == query {
			return value, nil
		}
	}
	return BusinessTrace{}, ErrNotFound
}
func (s *memoryStore) ListTraceEvents(_ context.Context, id string) ([]TraceEvent, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]TraceEvent(nil), s.events[id]...), nil
}
func (s *memoryStore) CreateFeedback(_ context.Context, v Feedback, a []Attribution) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.feedback[v.ID] = v
	s.attribution[v.ID] = append([]Attribution(nil), a...)
	return nil
}
func (s *memoryStore) GetFeedback(_ context.Context, id string) (Feedback, []Attribution, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.feedback[id]
	if !ok {
		return Feedback{}, nil, ErrNotFound
	}
	return v, append([]Attribution(nil), s.attribution[id]...), nil
}
func (s *memoryStore) CreateCandidate(_ context.Context, v StrategyCandidate) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.candidates[v.ID] = v
	return nil
}
func (s *memoryStore) UpdateCandidateStatus(_ context.Context, id string, status CandidateStatus, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.candidates[id]
	if !ok {
		return ErrNotFound
	}
	v.Status, v.UpdatedAt = status, at
	s.candidates[id] = v
	return nil
}
func (s *memoryStore) GetCandidate(_ context.Context, id string) (StrategyCandidate, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.candidates[id]
	if !ok {
		return StrategyCandidate{}, ErrNotFound
	}
	return v, nil
}
func (s *memoryStore) CreateReplayCase(_ context.Context, v ReplayCase) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.replays[v.ID] = v
	return nil
}
func (s *memoryStore) UpdateReplayStatus(_ context.Context, id string, status ReplayStatus, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.replays[id]
	if !ok {
		return ErrNotFound
	}
	v.Status, v.UpdatedAt = status, at
	s.replays[id] = v
	return nil
}
func (s *memoryStore) ListReplayCases(_ context.Context, suite string, status ReplayStatus) ([]ReplayCase, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []ReplayCase{}
	for _, v := range s.replays {
		if v.SuiteName == suite && (status == "" || v.Status == status) {
			out = append(out, v)
		}
	}
	return out, nil
}
func (s *memoryStore) CreateRegressionRun(_ context.Context, v RegressionRun) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.runs[v.ID] = v
	return nil
}
func (s *memoryStore) SaveRegressionResult(_ context.Context, v RegressionResult) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.results[v.RunID] = append(s.results[v.RunID], v)
	return nil
}
func (s *memoryStore) CompleteRegressionRun(_ context.Context, v RegressionRun) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.runs[v.ID] = v
	if ReleaseEligible(v) && v.CandidateID != "" {
		candidate := s.candidates[v.CandidateID]
		candidate.Status = CandidateReviewReady
		s.candidates[v.CandidateID] = candidate
	}
	return nil
}
func (s *memoryStore) GetRegressionRun(_ context.Context, id string) (RegressionRun, []RegressionResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.runs[id]
	if !ok {
		return RegressionRun{}, nil, ErrNotFound
	}
	return v, append([]RegressionResult(nil), s.results[id]...), nil
}
