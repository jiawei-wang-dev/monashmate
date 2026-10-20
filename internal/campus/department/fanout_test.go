package department

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
)

type fanoutRunnerStub struct {
	mu        sync.Mutex
	active    int
	maxActive int
	delays    map[string]time.Duration
	statuses  map[string]Status
	cancelled int
}

func (s *fanoutRunnerStub) Run(ctx context.Context, task DepartmentTask) (DepartmentResult, error) {
	s.mu.Lock()
	s.active++
	if s.active > s.maxActive {
		s.maxActive = s.active
	}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.active--
		s.mu.Unlock()
	}()
	select {
	case <-time.After(s.delays[task.TaskID]):
	case <-ctx.Done():
		s.mu.Lock()
		s.cancelled++
		s.mu.Unlock()
		return cancelledResult(task, ctx.Err()), ctx.Err()
	}
	status := s.statuses[task.TaskID]
	result := emptyResult(task)
	result.Status = status
	if status == StatusSuccess {
		result.StopReason = StopCompleted
		return result, nil
	}
	result.StopReason = StopInternalError
	result.Error = &SafeError{Code: "TEST_FAILURE", Message: "department execution failed"}
	return result, errors.New("department failure")
}

func TestFanoutDynamicBoundedNonFailFastAndDeterministic(t *testing.T) {
	runner := &fanoutRunnerStub{delays: map[string]time.Duration{
		"first": 40 * time.Millisecond, "second": 5 * time.Millisecond, "third": 15 * time.Millisecond,
	}, statuses: map[string]Status{"first": StatusSuccess, "second": StatusFailed, "third": StatusSuccess}}
	fanout, err := NewFanout(runner, FanoutConfig{MaxConcurrentDepartments: 2, GlobalTimeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	tasks := []DepartmentTask{{TaskID: "first", DepartmentID: fact.DepartmentJWC},
		{TaskID: "second", DepartmentID: fact.DepartmentCWC}, {TaskID: "third", DepartmentID: fact.DepartmentXSC}}
	result, err := fanout.Run(context.Background(), tasks)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != FanoutPartial || len(result.Results) != 3 || result.Results[0].TaskID != "first" ||
		result.Results[1].TaskID != "second" || result.Results[2].TaskID != "third" || runner.maxActive != 2 {
		t.Fatalf("fanout result=%#v max active=%d", result, runner.maxActive)
	}
	if result.Results[0].Status != StatusSuccess || result.Results[2].Status != StatusSuccess {
		t.Fatalf("department failure cancelled siblings: %#v", result.Results)
	}
}

func TestFanoutDepartmentTimeoutDoesNotCancelSiblings(t *testing.T) {
	runner := &fanoutRunnerStub{delays: map[string]time.Duration{}, statuses: map[string]Status{
		"academic": StatusSuccess, "finance": StatusTimeout, "student": StatusSuccess,
	}}
	fanout, _ := NewFanout(runner, FanoutConfig{MaxConcurrentDepartments: 3, GlobalTimeout: time.Second})
	result, err := fanout.Run(context.Background(), []DepartmentTask{{TaskID: "academic"},
		{TaskID: "finance"}, {TaskID: "student"}})
	if err != nil || result.Status != FanoutPartial || result.Results[0].Status != StatusSuccess ||
		result.Results[1].Status != StatusTimeout || result.Results[2].Status != StatusSuccess || runner.cancelled != 0 {
		t.Fatalf("internal timeout affected siblings: result=%#v err=%v cancelled=%d", result, err, runner.cancelled)
	}
}

func TestFanoutSingleAllSuccessAllFailedAndDynamicCount(t *testing.T) {
	tests := []struct {
		name   string
		count  int
		status Status
		want   FanoutStatus
	}{
		{name: "single", count: 1, status: StatusSuccess, want: FanoutSuccess},
		{name: "dynamic seven", count: 7, status: StatusSuccess, want: FanoutSuccess},
		{name: "all failed", count: 3, status: StatusFailed, want: FanoutFailed},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			runner := &fanoutRunnerStub{delays: map[string]time.Duration{}, statuses: map[string]Status{}}
			tasks := make([]DepartmentTask, 0, test.count)
			for index := 0; index < test.count; index++ {
				id := string(rune('a' + index))
				runner.statuses[id] = test.status
				tasks = append(tasks, DepartmentTask{TaskID: id, DepartmentID: fact.DepartmentJWC})
			}
			fanout, _ := NewFanout(runner, FanoutConfig{MaxConcurrentDepartments: 3, GlobalTimeout: time.Second})
			result, err := fanout.Run(context.Background(), tasks)
			if err != nil || result.Status != test.want || len(result.Results) != test.count {
				t.Fatalf("result=%#v err=%v", result, err)
			}
		})
	}
}

func TestFanoutParentCancellationAndGlobalTimeoutCancelAll(t *testing.T) {
	for _, test := range []struct {
		name    string
		parent  func() (context.Context, context.CancelFunc)
		timeout time.Duration
	}{
		{name: "parent cancellation", parent: func() (context.Context, context.CancelFunc) {
			ctx, cancel := context.WithCancel(context.Background())
			time.AfterFunc(20*time.Millisecond, cancel)
			return ctx, cancel
		}, timeout: time.Second},
		{name: "global timeout", parent: func() (context.Context, context.CancelFunc) {
			return context.WithCancel(context.Background())
		}, timeout: 20 * time.Millisecond},
	} {
		t.Run(test.name, func(t *testing.T) {
			runner := &fanoutRunnerStub{delays: map[string]time.Duration{"a": time.Second, "b": time.Second, "c": time.Second},
				statuses: map[string]Status{"a": StatusSuccess, "b": StatusSuccess, "c": StatusSuccess}}
			fanout, _ := NewFanout(runner, FanoutConfig{MaxConcurrentDepartments: 3, GlobalTimeout: test.timeout})
			ctx, cancel := test.parent()
			defer cancel()
			result, err := fanout.Run(ctx, []DepartmentTask{{TaskID: "a"}, {TaskID: "b"}, {TaskID: "c"}})
			if err == nil || result.Status != FanoutCancelled || runner.cancelled != 3 {
				t.Fatalf("result=%#v err=%v cancelled=%d", result, err, runner.cancelled)
			}
		})
	}
}
