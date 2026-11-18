package campusgraph

import (
	"context"
	"crypto/sha256"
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
	if config.Now == nil {
		config.Now = func() time.Time { return time.Now().UTC() }
	}
	if config.TraceRetention <= 0 {
		config.TraceRetention = 30 * 24 * time.Hour
	}
	config.IntentConfidence = normalizeIntentConfidencePolicy(config.IntentConfidence)
	if config.StrategyVersions == (StrategyVersions{}) {
		config.StrategyVersions = DefaultStrategyVersions()
	}
	config.Timeout = min(config.Timeout, 25*time.Second)
	if judge != nil {
		judge = &boundedJudge{model: judge}
	}
	runtime := &Runtime{intentModel: &boundedIntent{model: intentModel}, routeModel: &boundedRoute{model: routeModel},
		synthesis: &boundedSynthesis{model: synthesis}, judge: judge,
		sessions: sessions, memory: memoryService, fanout: fanout, context: contextAssembler, configs: configs,
		episodic: episodic, config: config}
	runtime.runner, runtime.compileErr = runtime.compile(ctx)
	if runtime.compileErr != nil {
		return nil, runtime.compileErr
	}
	return runtime, nil
}

func (r *Runtime) Run(ctx context.Context, request Request) (result CampusFinalResult, resultErr error) {
	started := r.now()
	if r == nil || r.runner == nil || r.compileErr != nil {
		return CampusFinalResult{}, fmt.Errorf("%w: graph is not compiled", ErrUnavailable)
	}
	if err := validateRequest(request); err != nil {
		return CampusFinalResult{}, err
	}
	request.ExecutionMode = normalizeExecutionMode(request.ExecutionMode)
	request.ResponseID = "resp_" + request.RequestID
	if request.TraceMetadata == nil {
		request.TraceMetadata = map[string]string{}
	}
	runContext, cancel := context.WithTimeout(ctx, r.config.Timeout)
	defer cancel()
	if r.config.BusinessTrace != nil && request.ExecutionMode != ExecutionModeReplay {
		subject := sha256.Sum256([]byte(request.Principal.UserID))
		traceID, err := r.config.BusinessTrace.Start(runContext, BusinessTraceStart{RequestID: request.RequestID,
			ResponseID: request.ResponseID, SessionID: request.SessionID, UserID: request.Principal.UserID,
			Query: strings.TrimSpace(request.RawQuery), StructuredInput: cloneStructured(request.StructuredInput),
			Principal: PrincipalSnapshot{SubjectHash: fmt.Sprintf("%x", subject[:12]), Role: string(request.Principal.Role),
				GlobalScope:     request.Principal.DepartmentScope.Global,
				DepartmentScope: sortedDepartmentScope(request.Principal.DepartmentScope.Departments)},
			AsOf: request.AsOf.UTC(), Mode: request.ExecutionMode, StartedAt: started,
			RetentionUntil: started.Add(r.config.TraceRetention), StrategyVersions: r.config.StrategyVersions})
		if err != nil {
			request.TraceMetadata["business_trace_degraded"] = "start_failed"
			metrics.ObserveCampusBusinessTraceWrite("start", false)
		} else {
			request.BusinessTraceID = traceID
			metrics.ObserveCampusBusinessTraceWrite("start", true)
		}
	}
	runContext, span := observability.StartSpan(runContext, "campus.global.run",
		attribute.Int("query_length", len(request.RawQuery)))
	defer func() {
		if recovered := recover(); recovered != nil {
			if request.BusinessTraceID != "" && r.config.BusinessTrace != nil {
				completionContext, completionCancel := context.WithTimeout(context.Background(), 2*time.Second)
				_ = r.config.BusinessTrace.Complete(completionContext, request.BusinessTraceID, BusinessTraceCompletion{
					CompletedAt: r.now(), Status: "failed", ErrorCode: "PANIC",
					Snapshot: BusinessTraceSnapshot{StrategyVersions: r.config.StrategyVersions,
						Latency: LatencySummary{TotalMS: r.now().Sub(started).Milliseconds(), NodesMS: map[string]int64{}}}})
				completionCancel()
			}
			panic(recovered)
		}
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
	if resultErr != nil && runContext.Err() != nil {
		resultErr = errors.Join(resultErr, runContext.Err())
	}
	if resultErr != nil && result.Outcome == "" {
		errorCode := traceErrorCode(resultErr)
		metadata := cloneStrings(request.TraceMetadata)
		metadata["error_code"] = errorCode
		result = CampusFinalResult{
			TraceID:    request.BusinessTraceID,
			ResponseID: request.ResponseID,
			Outcome:    OutcomeFailed,
			SessionID:  request.SessionID,
			Trace: GlobalTraceData{
				FinalOutcome: OutcomeFailed,
				Metadata:     metadata,
				Events: []TraceEvent{{Node: "runtime", Outcome: "error", Duration: r.now().Sub(started),
					Attributes: map[string]string{"error_code": errorCode}}},
			},
		}
	}
	if resultErr != nil && request.BusinessTraceID != "" && r.config.BusinessTrace != nil {
		completionContext, completionCancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer completionCancel()
		completionErr := r.config.BusinessTrace.Complete(completionContext, request.BusinessTraceID, BusinessTraceCompletion{
			CompletedAt: r.now(), Outcome: result.Outcome, Status: traceCompletionStatus(result.Outcome, resultErr),
			ErrorCode: traceErrorCode(resultErr), Snapshot: BusinessTraceSnapshot{StrategyVersions: r.config.StrategyVersions,
				Latency: LatencySummary{TotalMS: r.now().Sub(started).Milliseconds(), NodesMS: map[string]int64{}}}})
		metrics.ObserveCampusBusinessTraceWrite("complete", completionErr == nil)
	}
	return result, resultErr
}

func (r *Runtime) now() time.Time {
	if r != nil && r.config.Now != nil {
		return r.config.Now().UTC()
	}
	return time.Now().UTC()
}

func validateRequest(request Request) error {
	if strings.TrimSpace(request.RequestID) == "" || strings.TrimSpace(request.SessionID) == "" ||
		strings.TrimSpace(request.Principal.UserID) == "" || strings.TrimSpace(request.RawQuery) == "" || request.AsOf.IsZero() {
		return fmt.Errorf("%w: request, session, principal, query, and as-of time are required", ErrInvalidInput)
	}
	if !request.Principal.Role.Valid() {
		return fmt.Errorf("%w: principal role is invalid", ErrInvalidInput)
	}
	if mode := normalizeExecutionMode(request.ExecutionMode); mode != ExecutionModeOnline && mode != ExecutionModeReplay {
		return fmt.Errorf("%w: execution mode is invalid", ErrInvalidInput)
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
	if request.ExecutionMode == ExecutionModeReplay && request.Replay != nil && request.Replay.SessionFocus != nil {
		focus = *request.Replay.SessionFocus
		focus.SessionID, focus.UserID = request.SessionID, request.Principal.UserID
		focusAvailable = true
	} else if request.ExecutionMode != ExecutionModeReplay && r.sessions != nil {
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
	input := IntentModelInput{Query: request.RawQuery,
		Structured: request.StructuredInput, SessionIntent: focus.CurrentIntent,
		SessionSlots: cloneStrings(focus.Slots), PendingQuestion: focus.PendingClarification,
		SessionDepartments: permittedFocusDepartments(focus, request.Principal), SessionTopic: boundedTopic(focus.CurrentEntities["topic"])}
	if len(input.SessionDepartments) == 0 {
		input.SessionTopic = ""
	}
	modelCtx, cancelModel := context.WithTimeout(ctx, 5*time.Second)
	var proposal IntentProposal
	var err error
	if ids := refundWorkflowDepartments(input.Query); refundStatusQuestion.MatchString(strings.TrimSpace(input.Query)) && len(ids) == 1 {
		proposal = IntentProposal{Type: IntentKnowledgeQuery, Confidence: 1, ReasonCode: "explicit_refund_status"}
	} else {
		proposal, err = r.intentModel.Recognize(modelCtx, input)
	}
	timedOut := errors.Is(err, context.DeadlineExceeded) || modelCtx.Err() == context.DeadlineExceeded
	cancelModel()
	if timedOut && ctx.Err() == nil && (len(detectCampusDepartments(input.Query)) > 0 ||
		len(input.Structured.RequestedDepartments) > 0 || input.PendingQuestion != "") {
		proposal, err = (DeterministicModels{}).Recognize(ctx, input)
	}
	if err != nil || !validIntentType(proposal.Type) {
		proposal = IntentProposal{Type: IntentFallback, Confidence: 0, ReasonCode: "invalid_intent_model_output"}
	}
	proposal = recoverInvalidIntentWithExplicitRoute(request.RawQuery, request.StructuredInput, proposal)
	proposal = enrichIntentProposal(request.RawQuery, proposal)
	proposal = reconcileFollowUpIntent(request, focus, focusAvailable, proposal)
	proposal = clarifyUnresolvedReference(request, focus, focusAvailable, proposal)
	intent := mergeIntent(proposal, request.StructuredInput, focus, focusAvailable, r.config.IntentConfidence)
	clarification := buildClarification(intent)
	if clarification != nil {
		intent.Decision = DecisionClarify
	}
	outcome = string(intent.Decision)
	return nodeSignal{}, compose.ProcessState[*CampusGraphState](ctx, func(_ context.Context, state *CampusGraphState) error {
		state.RequestID, state.SessionID = request.RequestID, request.SessionID
		state.Principal, state.RawQuery = request.Principal, strings.TrimSpace(request.RawQuery)
		state.StructuredInput, state.AsOf = cloneStructured(request.StructuredInput), request.AsOf.UTC()
		state.ExecutionMode, state.Replay = request.ExecutionMode, request.Replay
		state.BusinessTraceID, state.ResponseID, state.StartedAt = request.BusinessTraceID, request.ResponseID, started
		state.RestoredSessionFocus, state.SessionFocusAvailable = focus, focusAvailable
		state.Intent, state.Slots, state.Clarification = intent, cloneStrings(intent.Slots), clarification
		state.RetryState = RetryState{}
		state.DegradedFlags.SessionUnavailable = degraded
		if request.TraceMetadata["business_trace_degraded"] != "" {
			state.DegradedFlags.TraceUnavailable = true
			state.DegradedFlags.Reasons = append(state.DegradedFlags.Reasons, "business_trace_start_failed")
		}
		if degradedReason != "" {
			state.DegradedFlags.Reasons = append(state.DegradedFlags.Reasons, degradedReason)
		}
		state.TraceMetadata = GlobalTraceData{IntentOutcome: string(intent.Decision),
			Degraded: state.DegradedFlags, Metadata: cloneStrings(request.TraceMetadata)}
		state.TraceMetadata.Events = append(state.TraceMetadata.Events,
			TraceEvent{Node: "intent", Outcome: outcome, Duration: time.Since(started)})
		r.recordBusinessEvent(ctx, state, BusinessTraceEvent{Type: EventIntentCompleted,
			Timestamp: r.now(), Outcome: outcome, Payload: IntentEventPayload{Intent: intent}})
		return nil
	})
}

func errorsIsSessionNotFound(err error) bool {
	return err == nil || errors.Is(err, session.ErrNotFound)
}
