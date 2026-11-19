package department

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/observability"
	metrics "github.com/jiawei-wang-dev/WatchOps-Lite/internal/observability/metrics"
	"go.opentelemetry.io/otel/attribute"
)

type DepartmentRunner interface {
	Run(context.Context, DepartmentTask) (DepartmentResult, error)
}

type FanoutConfig struct {
	MaxConcurrentDepartments int
	GlobalTimeout            time.Duration
}

type Fanout struct {
	runner DepartmentRunner
	config FanoutConfig
}

func NewFanout(runner DepartmentRunner, config FanoutConfig) (*Fanout, error) {
	if runner == nil || config.MaxConcurrentDepartments <= 0 || config.GlobalTimeout <= 0 {
		return nil, fmt.Errorf("%w: runner, concurrency, and global timeout are required", ErrInvalidConfig)
	}
	return &Fanout{runner: runner, config: config}, nil
}

func (f *Fanout) Run(ctx context.Context, tasks []DepartmentTask) (FanoutResult, error) {
	if err := (TaskPlan{Tasks: tasks}).Validate(); err != nil {
		return FanoutResult{}, err
	}
	started := time.Now()
	result := FanoutResult{Results: make([]DepartmentResult, len(tasks))}
	runContext, cancel := context.WithTimeout(ctx, f.config.GlobalTimeout)
	defer cancel()
	runContext, span := observability.StartSpan(runContext, "campus.department.fanout",
		attribute.Int("department_task_count", len(tasks)),
		attribute.Int("max_concurrent_departments", f.config.MaxConcurrentDepartments))
	defer func() {
		metrics.ObserveCampusDepartmentFanout(string(result.Status), countResultStatus(result.Results, StatusPartial), result.Latency)
		span.SetAttributes(attribute.String("fanout_status", string(result.Status)),
			attribute.Int("partial_success_count", countResultStatus(result.Results, StatusPartial)),
			attribute.Int("success_count", countResultStatus(result.Results, StatusSuccess)),
			attribute.Int("failure_count", len(result.Results)-countResultStatus(result.Results, StatusSuccess)-countResultStatus(result.Results, StatusPartial)),
			attribute.Int64("fanout_latency_ms", result.Latency.Milliseconds()))
		span.End()
	}()
	if len(tasks) == 0 {
		result.Status, result.Latency = FanoutSuccess, time.Since(started)
		return result, nil
	}
	semaphore := make(chan struct{}, f.config.MaxConcurrentDepartments)
	var wait sync.WaitGroup
	for index, task := range tasks {
		index, task := index, task
		wait.Add(1)
		go func() {
			defer wait.Done()
			select {
			case semaphore <- struct{}{}:
				defer func() { <-semaphore }()
			case <-runContext.Done():
				result.Results[index] = cancelledResult(task, runContext.Err())
				return
			}
			departmentResult, err := f.runner.Run(runContext, task)
			if err != nil && departmentResult.Status == "" {
				departmentResult = failedResult(task, err)
			}
			result.Results[index] = departmentResult
		}()
	}
	wait.Wait()
	result.Latency = time.Since(started)
	result.Status = aggregateFanoutStatus(result.Results, ctx.Err(), runContext.Err())
	if ctx.Err() != nil {
		return result, ctx.Err()
	}
	if runContext.Err() != nil {
		return result, runContext.Err()
	}
	return result, nil
}

func aggregateFanoutStatus(results []DepartmentResult, parentErr, runErr error) FanoutStatus {
	if parentErr != nil || runErr != nil {
		return FanoutCancelled
	}
	success, useful := 0, 0
	for _, result := range results {
		switch result.Status {
		case StatusSuccess:
			success++
			useful++
		case StatusPartial:
			useful++
		}
	}
	if success == len(results) {
		return FanoutSuccess
	}
	if useful > 0 {
		return FanoutPartial
	}
	return FanoutFailed
}

func cancelledResult(task DepartmentTask, err error) DepartmentResult {
	result := emptyResult(task)
	result.Status, result.StopReason = StatusFailed, StopCancelled
	result.Error = &SafeError{Code: "CANCELLED", Message: "department execution cancelled"}
	if err == context.DeadlineExceeded {
		result.StopReason = StopTimeout
		result.Error = &SafeError{Code: "TIMEOUT", Message: "department execution timed out"}
	}
	result.Trace.Status, result.Trace.StopReason = result.Status, result.StopReason
	return result
}

func failedResult(task DepartmentTask, _ error) DepartmentResult {
	result := emptyResult(task)
	result.Status, result.StopReason = StatusFailed, StopInternalError
	result.Error = &SafeError{Code: "INTERNAL_ERROR", Message: "department execution failed"}
	result.Trace.Status, result.Trace.StopReason = result.Status, result.StopReason
	return result
}

func countResultStatus(results []DepartmentResult, status Status) int {
	count := 0
	for _, result := range results {
		if result.Status == status {
			count++
		}
	}
	return count
}
