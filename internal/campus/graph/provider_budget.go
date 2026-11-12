package campusgraph

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/evidence"
)

type providerBudget struct {
	mu       sync.Mutex
	failures int
	retryAt  time.Time
	probing  bool
}

func callProvider[T any](ctx context.Context, budget *providerBudget, timeout time.Duration, call func(context.Context) (T, error)) (T, error) {
	var zero T
	budget.mu.Lock()
	if time.Now().Before(budget.retryAt) || budget.probing {
		budget.mu.Unlock()
		return zero, context.DeadlineExceeded
	}
	generation := budget.retryAt
	budget.probing = !generation.IsZero()
	budget.mu.Unlock()

	child, cancel := context.WithTimeout(ctx, timeout)
	value, err := call(child)
	if child.Err() != nil {
		err = child.Err()
	}
	cancel()

	budget.mu.Lock()
	defer budget.mu.Unlock()
	if budget.retryAt != generation {
		return value, err
	}
	budget.probing = false
	if err == nil {
		budget.failures = 0
		budget.retryAt = time.Time{}
	} else if ctx.Err() == nil && errors.Is(err, context.DeadlineExceeded) {
		budget.failures++
		if budget.failures >= 3 {
			budget.retryAt = time.Now().Add(30 * time.Second)
		}
	}
	return value, err
}

type boundedRoute struct {
	model  RouteModel
	budget providerBudget
}

func (m *boundedRoute) Plan(ctx context.Context, input RouteModelInput) (RouteProposal, error) {
	return callProvider(ctx, &m.budget, 4*time.Second, func(ctx context.Context) (RouteProposal, error) {
		return m.model.Plan(ctx, input)
	})
}

type boundedJudge struct {
	model  SemanticFactJudge
	budget providerBudget
}

func (m *boundedJudge) Judge(ctx context.Context, claim Claim, items []evidence.GovernedEvidence) (SemanticSupport, error) {
	return callProvider(ctx, &m.budget, 3*time.Second, func(ctx context.Context) (SemanticSupport, error) {
		return m.model.Judge(ctx, claim, items)
	})
}

type boundedSynthesis struct {
	model  SynthesisModel
	budget providerBudget
}

func (m *boundedSynthesis) Generate(ctx context.Context, input SynthesisInput) (AnswerDraft, error) {
	return callProvider(ctx, &m.budget, 7*time.Second, func(ctx context.Context) (AnswerDraft, error) {
		return m.model.Generate(ctx, input)
	})
}

type boundedIntent struct {
	model  IntentModel
	budget providerBudget
}

func (m *boundedIntent) Recognize(ctx context.Context, input IntentModelInput) (IntentProposal, error) {
	return callProvider(ctx, &m.budget, 4*time.Second, func(ctx context.Context) (IntentProposal, error) {
		return m.model.Recognize(ctx, input)
	})
}
