package release

import (
	"context"
	"errors"

	graph "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/graph"
)

var ErrShadowUnavailable = errors.New("campus shadow executor unavailable")

type GraphExecutor interface {
	Run(context.Context, graph.Request) (graph.CampusFinalResult, error)
}

// ShadowRunner reuses the replay isolation boundary: no live Session/Episodic
// writes and only replay-safe tools. It is deliberately not wired to traffic.
type ShadowRunner struct{ executor GraphExecutor }

func NewShadowRunner(executor GraphExecutor) (*ShadowRunner, error) {
	if executor == nil {
		return nil, ErrShadowUnavailable
	}
	return &ShadowRunner{executor: executor}, nil
}

func (r *ShadowRunner) Run(ctx context.Context, request graph.Request) (graph.CampusFinalResult, error) {
	request.ExecutionMode = graph.ExecutionModeReplay
	request.BusinessTraceID = ""
	request.ResponseID = ""
	if request.Replay == nil {
		request.Replay = &graph.ReplaySnapshot{}
	}
	return r.executor.Run(ctx, request)
}
