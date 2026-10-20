package campusgraph

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/cloudwego/eino/compose"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/session"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/observability"
	metrics "github.com/jiawei-wang-dev/WatchOps-Lite/internal/observability/metrics"
	"go.opentelemetry.io/otel/attribute"
)

const (
	graphName            = "campus_global_agent"
	nodeIntent           = "campus_intent"
	nodeRoute            = "campus_route"
	nodeMemory           = "campus_memory"
	nodeDepartmentFanout = "campus_department_fanout"
	nodeContext          = "campus_context"
	nodeSynthesis        = "campus_synthesis"
	nodeVerify           = "campus_verify"
	nodeRetrySynthesis   = "campus_retry_synthesis"
	nodeFinalizeEarly    = "campus_finalize_early"
	nodeFinalizeVerified = "campus_finalize_verified"
	nodeFinalizeRetried  = "campus_finalize_retried"
)

type nodeSignal struct{}
type parallelSignal struct{}

type graphRunner interface {
	Invoke(context.Context, Request, ...compose.Option) (CampusFinalResult, error)
}

type Runtime struct {
	intentModel IntentModel
	routeModel  RouteModel
	synthesis   SynthesisModel
	judge       SemanticFactJudge
	sessions    SessionService
	memory      MemoryService
	fanout      DepartmentFanout
	context     ContextAssembler
	configs     DepartmentConfigRegistry
	episodic    EpisodicHook
	config      Config
	runner      graphRunner
	compileErr  error
}

func NewRuntime(
	ctx context.Context,
	intentModel IntentModel,
	routeModel RouteModel,
	synthesis SynthesisModel,
	judge SemanticFactJudge,
	sessions SessionService,
	memoryService MemoryService,
	fanout DepartmentFanout,
	contextAssembler ContextAssembler,
	configs DepartmentConfigRegistry,
	episodic EpisodicHook,
	config Config,
) (*Runtime, error) {
	if intentModel == nil || routeModel == nil || synthesis == nil || fanout == nil ||
		contextAssembler == nil || configs == nil || config.Timeout <= 0 || config.RetryBudget.MaxSynthesisRetries < 0 ||
		config.RetryBudget.MaxDepartmentRetries < 0 {
		return nil, fmt.Errorf("%w: models, fanout, context, registry, timeout, and non-negative retries are required", ErrInvalidConfig)
	}
	runtime := &Runtime{intentModel: intentModel, routeModel: routeModel, synthesis: synthesis, judge: judge,
		sessions: sessions, memory: memoryService, fanout: fanout, context: contextAssembler, configs: configs,
		episodic: episodic, config: config}
	runtime.runner, runtime.compileErr = runtime.compile(ctx)
	if runtime.compileErr != nil {
		return nil, runtime.compileErr
	}
	return runtime, nil
}

func (r *Runtime) Run(ctx context.Context, request Request) (result CampusFinalResult, resultErr error) {
	started := time.Now()
	if r == nil || r.runner == nil || r.compileErr != nil {
		return CampusFinalResult{}, fmt.Errorf("%w: graph is not compiled", ErrUnavailable)
	}
	if err := validateRequest(request); err != nil {
		return CampusFinalResult{}, err
	}
	runContext, cancel := context.WithTimeout(ctx, r.config.Timeout)
	defer cancel()
	runContext, span := observability.StartSpan(runContext, "campus.global.run",
		attribute.Int("query_length", len(request.RawQuery)))
	defer func() {
		outcome := string(result.Outcome)
		if outcome == "" {
			outcome = "error"
		}
		metrics.ObserveCampusGlobalRuntime(outcome, time.Since(started))
		span.SetAttributes(attribute.String("final_outcome", outcome),
			attribute.Int64("runtime_ms", time.Since(started).Milliseconds()))
		if resultErr != nil {
			observability.MarkError(span, "Campus global graph failed")
		}
		span.End()
	}()
	result, resultErr = r.runner.Invoke(runContext, request)
	return result, resultErr
}

func validateRequest(request Request) error {
	if strings.TrimSpace(request.RequestID) == "" || strings.TrimSpace(request.SessionID) == "" ||
		strings.TrimSpace(request.Principal.UserID) == "" || strings.TrimSpace(request.RawQuery) == "" || request.AsOf.IsZero() {
		return fmt.Errorf("%w: request, session, principal, query, and as-of time are required", ErrInvalidInput)
	}
	if !request.Principal.Role.Valid() {
		return fmt.Errorf("%w: principal role is invalid", ErrInvalidInput)
	}
	return nil
}

func (r *Runtime) compile(ctx context.Context) (compose.Runnable[Request, CampusFinalResult], error) {
	graph := compose.NewGraph[Request, CampusFinalResult](compose.WithGenLocalState(func(context.Context) *CampusGraphState {
		return &CampusGraphState{}
	}))
	nodes := []struct {
		key     string
		lambda  *compose.Lambda
		options []compose.GraphAddNodeOpt
	}{
		{nodeIntent, compose.InvokableLambda(r.intentNode), nil},
		{nodeRoute, compose.InvokableLambda(r.routeNode), nil},
		{nodeMemory, compose.InvokableLambda(r.memoryNode), []compose.GraphAddNodeOpt{compose.WithOutputKey(nodeMemory)}},
		{nodeDepartmentFanout, compose.InvokableLambda(r.departmentFanoutNode), []compose.GraphAddNodeOpt{compose.WithOutputKey(nodeDepartmentFanout)}},
		{nodeContext, compose.InvokableLambda(r.contextNode), nil},
		{nodeSynthesis, compose.InvokableLambda(r.synthesisNode), nil},
		{nodeVerify, compose.InvokableLambda(r.verifyNode), nil},
		{nodeRetrySynthesis, compose.InvokableLambda(r.retrySynthesisNode), nil},
		{nodeFinalizeEarly, compose.InvokableLambda(r.finalizeNode), nil},
		{nodeFinalizeVerified, compose.InvokableLambda(r.finalizeNode), nil},
		{nodeFinalizeRetried, compose.InvokableLambda(r.finalizeNode), nil},
	}
	for _, current := range nodes {
		options := append([]compose.GraphAddNodeOpt{compose.WithNodeName(current.key)}, current.options...)
		if err := graph.AddLambdaNode(current.key, current.lambda, options...); err != nil {
			return nil, fmt.Errorf("add Campus graph node %q: %w", current.key, err)
		}
	}
	for _, edge := range [][2]string{
		{compose.START, nodeIntent},
		{nodeMemory, nodeContext},
		{nodeDepartmentFanout, nodeContext},
		{nodeContext, nodeSynthesis},
		{nodeSynthesis, nodeVerify},
		{nodeRetrySynthesis, nodeFinalizeRetried},
		{nodeFinalizeEarly, compose.END},
		{nodeFinalizeVerified, compose.END},
		{nodeFinalizeRetried, compose.END},
	} {
		if err := graph.AddEdge(edge[0], edge[1]); err != nil {
			return nil, fmt.Errorf("add Campus graph edge %q -> %q: %w", edge[0], edge[1], err)
		}
	}
	if err := graph.AddBranch(nodeIntent, compose.NewGraphBranch(intentBranch,
		map[string]bool{nodeRoute: true, nodeFinalizeEarly: true})); err != nil {
		return nil, fmt.Errorf("add Campus intent branch: %w", err)
	}
	if err := graph.AddBranch(nodeRoute, compose.NewGraphMultiBranch(routeBranch,
		map[string]bool{nodeMemory: true, nodeDepartmentFanout: true, nodeFinalizeEarly: true})); err != nil {
		return nil, fmt.Errorf("add Campus route branch: %w", err)
	}
	if err := graph.AddBranch(nodeVerify, compose.NewGraphBranch(verificationBranch,
		map[string]bool{nodeRetrySynthesis: true, nodeFinalizeVerified: true})); err != nil {
		return nil, fmt.Errorf("add Campus verification branch: %w", err)
	}
	runnable, err := graph.Compile(ctx, compose.WithGraphName(graphName),
		compose.WithNodeTriggerMode(compose.AllPredecessor))
	if err != nil {
		return nil, fmt.Errorf("compile Campus typed Eino graph: %w", err)
	}
	return runnable, nil
}

func intentBranch(ctx context.Context, _ nodeSignal) (string, error) {
	next := nodeRoute
	err := compose.ProcessState[*CampusGraphState](ctx, func(_ context.Context, state *CampusGraphState) error {
		if state.Intent.Decision != DecisionProceed {
			next = nodeFinalizeEarly
		}
		return nil
	})
	return next, err
}

func routeBranch(ctx context.Context, _ nodeSignal) (map[string]bool, error) {
	next := map[string]bool{nodeMemory: true, nodeDepartmentFanout: true}
	err := compose.ProcessState[*CampusGraphState](ctx, func(_ context.Context, state *CampusGraphState) error {
		if state.Intent.Decision != DecisionProceed || len(state.DepartmentTasks) == 0 {
			next = map[string]bool{nodeFinalizeEarly: true}
		}
		return nil
	})
	return next, err
}

func verificationBranch(ctx context.Context, _ nodeSignal) (string, error) {
	next := nodeFinalizeVerified
	err := compose.ProcessState[*CampusGraphState](ctx, func(_ context.Context, state *CampusGraphState) error {
		if state.Verification.Outcome == VerificationRetry {
			next = nodeRetrySynthesis
		}
		return nil
	})
	return next, err
}

func (r *Runtime) intentNode(ctx context.Context, request Request) (nodeSignal, error) {
	started := time.Now()
	outcome := "error"
	ctx, span := observability.StartSpan(ctx, "campus.global.intent")
	defer func() {
		metrics.ObserveCampusGlobalNode("intent", outcome, time.Since(started))
		span.SetAttributes(attribute.String("outcome", outcome))
		span.End()
	}()
	focus := session.Empty(request.SessionID, request.Principal.UserID)
	focusAvailable := false
	degraded := false
	degradedReason := ""
	if r.sessions != nil {
		loaded, err := r.sessions.Load(ctx, request.SessionID, request.Principal.UserID)
		switch {
		case err == nil && loaded.UserID == request.Principal.UserID && loaded.SessionID == request.SessionID:
			focus, focusAvailable = loaded, true
		case err == nil:
			degraded, degradedReason = true, "session_owner_mismatch"
		case errorsIsSessionNotFound(err):
		case err != nil:
			degraded, degradedReason = true, "session_unavailable"
		}
	}
	proposal, err := r.intentModel.Recognize(ctx, IntentModelInput{Query: request.RawQuery,
		Structured: request.StructuredInput, SessionIntent: focus.CurrentIntent,
		SessionSlots: cloneStrings(focus.Slots), PendingQuestion: focus.PendingClarification})
	if err != nil || !validIntentType(proposal.Type) {
		proposal = IntentProposal{Type: IntentFallback, Confidence: 0, ReasonCode: "invalid_intent_model_output"}
	}
	intent := mergeIntent(proposal, request.StructuredInput, focus, focusAvailable)
	clarification := buildClarification(intent)
	if clarification != nil {
		intent.Decision = DecisionClarify
	}
	outcome = string(intent.Decision)
	return nodeSignal{}, compose.ProcessState[*CampusGraphState](ctx, func(_ context.Context, state *CampusGraphState) error {
		state.RequestID, state.SessionID = request.RequestID, request.SessionID
		state.Principal, state.RawQuery = request.Principal, strings.TrimSpace(request.RawQuery)
		state.StructuredInput, state.AsOf = cloneStructured(request.StructuredInput), request.AsOf.UTC()
		state.RestoredSessionFocus, state.SessionFocusAvailable = focus, focusAvailable
		state.Intent, state.Slots, state.Clarification = intent, cloneStrings(intent.Slots), clarification
		state.RetryState = RetryState{}
		state.DegradedFlags.SessionUnavailable = degraded
		if degradedReason != "" {
			state.DegradedFlags.Reasons = append(state.DegradedFlags.Reasons, degradedReason)
		}
		state.TraceMetadata = GlobalTraceData{IntentOutcome: string(intent.Decision),
			Degraded: state.DegradedFlags, Metadata: cloneStrings(request.TraceMetadata)}
		state.TraceMetadata.Events = append(state.TraceMetadata.Events,
			TraceEvent{Node: "intent", Outcome: outcome, Duration: time.Since(started)})
		return nil
	})
}

func errorsIsSessionNotFound(err error) bool {
	return err == nil || errors.Is(err, session.ErrNotFound)
}
