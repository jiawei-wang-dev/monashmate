package department

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	einotool "github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/agent/control"
	campusevidence "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/evidence"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	toolguard "github.com/jiawei-wang-dev/WatchOps-Lite/internal/tool/guard"
	toolruntime "github.com/jiawei-wang-dev/WatchOps-Lite/internal/tool/runtime"
)

const (
	toolStatusSuccess = "success"
	toolStatusFailed  = "failed"
	toolStatusBlocked = "blocked"

	defaultToolResultLimit  = 10
	maxToolQueryRunes       = 4096
	maxToolRequirementKeys  = 32
	maxToolRequirementRunes = 128
)

type ToolContext struct {
	PrincipalUserID    string
	DepartmentID       fact.DepartmentID
	AllowedDepartments []fact.DepartmentID
	TaskID             string
	TraceID            string
}

type ToolArguments struct {
	Query           string            `json:"query"`
	DepartmentID    fact.DepartmentID `json:"department_id"`
	RequirementKeys []string          `json:"requirement_keys,omitempty"`
	Limit           int               `json:"limit,omitempty"`
}

type ToolResult struct {
	Summary  string                             `json:"summary"`
	Evidence []campusevidence.ToolEvidenceInput `json:"-"`
	Metadata map[string]any                     `json:"-"`
}

type Tool interface {
	Name() string
	Description() string
	Timeout() time.Duration
	Execute(context.Context, ToolContext, ToolArguments) (ToolResult, error)
}

// ReplaySafeTool is opt-in. Tools without this marker are never invoked while
// a DepartmentTask is running in replay mode.
type ReplaySafeTool interface {
	Tool
	ReplaySafe() bool
}

type ToolRegistry struct {
	tools map[string]Tool
}

func NewToolRegistry(tools []Tool) (*ToolRegistry, error) {
	registry := &ToolRegistry{tools: make(map[string]Tool, len(tools))}
	for _, tool := range tools {
		if tool == nil || strings.TrimSpace(tool.Name()) == "" || tool.Timeout() <= 0 {
			return nil, fmt.Errorf("%w: tool name and timeout are required", ErrInvalidConfig)
		}
		name := strings.TrimSpace(tool.Name())
		if _, exists := registry.tools[name]; exists {
			return nil, fmt.Errorf("%w: duplicate tool %q", ErrInvalidConfig, name)
		}
		registry.tools[name] = tool
	}
	return registry, nil
}

func (r *ToolRegistry) Resolve(allowlist []string) ([]Tool, error) {
	if len(allowlist) == 0 {
		return []Tool{}, nil
	}
	if r == nil {
		return nil, fmt.Errorf("%w: registry is nil", ErrToolNotFound)
	}
	result := make([]Tool, 0, len(allowlist))
	for _, name := range uniqueStrings(allowlist) {
		tool, ok := r.tools[name]
		if !ok {
			return nil, fmt.Errorf("%w: %s", ErrToolNotFound, name)
		}
		result = append(result, tool)
	}
	return result, nil
}

func (r *ToolRegistry) ResolveForReplay(allowlist []string) ([]Tool, error) {
	resolved, err := r.Resolve(allowlist)
	if err != nil {
		return nil, err
	}
	result := make([]Tool, 0, len(resolved))
	for _, candidate := range resolved {
		safe, ok := candidate.(ReplaySafeTool)
		if ok && safe.ReplaySafe() {
			result = append(result, candidate)
		}
	}
	return result, nil
}

type executionState struct {
	mu              sync.Mutex
	task            DepartmentTask
	requirements    []campusevidence.CoverageRequirement
	processor       EvidenceProcessor
	rawEvidence     []campusevidence.RawEvidence
	report          campusevidence.EvidenceReport
	budget          *control.ExecutionBudget
	stopReason      StopReason
	toolRuns        []ToolRun
	noProgressCount int
	noProgressLimit int
	toolSemaphore   chan struct{}
}

func newExecutionState(
	task DepartmentTask,
	requirements []campusevidence.CoverageRequirement,
	processor EvidenceProcessor,
	rawEvidence []campusevidence.RawEvidence,
	report campusevidence.EvidenceReport,
	config DepartmentConfig,
) *executionState {
	controlConfig := control.DefaultConfig()
	controlConfig.MaxIterations = config.MaxSteps
	controlConfig.MaxToolCalls = config.MaxToolCalls
	controlConfig.MaxRepeatedToolCalls = 1
	controlConfig.TotalExecutionTimeout = config.Timeout
	return &executionState{task: task, requirements: requirements, processor: processor,
		rawEvidence: append([]campusevidence.RawEvidence(nil), rawEvidence...), report: report,
		budget: control.NewExecutionBudget(controlConfig), noProgressLimit: config.NoProgressLimit,
		toolSemaphore: make(chan struct{}, config.MaxConcurrentToolCalls)}
}

func (s *executionState) currentStop() StopReason {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stopReason
}

func (s *executionState) stop(reason StopReason) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopReason == "" {
		s.stopReason = reason
	}
}

func (s *executionState) snapshot() (campusevidence.EvidenceReport, []ToolRun, StopReason) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.report, append([]ToolRun(nil), s.toolRuns...), s.stopReason
}

func (s *executionState) appendRun(run ToolRun) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.toolRuns = append(s.toolRuns, run)
}

func (s *executionState) governToolEvidence(ctx context.Context, inputs []campusevidence.ToolEvidenceInput) (campusevidence.EvidenceReport, int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	beforeEvidence := len(s.report.ValidEvidence)
	beforeCoverage := len(s.report.Coverage.Satisfied)
	for _, input := range inputs {
		item, err := campusevidence.FromTool(input)
		if err != nil {
			continue
		}
		s.rawEvidence = append(s.rawEvidence, item)
	}
	report, err := s.processor.Process(ctx, campusevidence.ProcessRequest{
		Evidence:           append([]campusevidence.RawEvidence(nil), s.rawEvidence...),
		AllowedDepartments: []fact.DepartmentID{s.task.DepartmentID},
		AsOf:               s.task.AsOf, Requirements: append([]campusevidence.CoverageRequirement(nil), s.requirements...),
	})
	if err != nil {
		return s.report, 0, err
	}
	s.report = report
	added := len(report.ValidEvidence) - beforeEvidence
	if added <= 0 && len(report.Coverage.Satisfied) == beforeCoverage {
		s.noProgressCount++
	} else {
		s.noProgressCount = 0
	}
	if report.Coverage.Complete {
		s.stopReason = StopCoverageSatisfied
	} else if s.noProgressCount >= s.noProgressLimit {
		s.stopReason = StopNoProgress
	}
	return report, max(0, added), nil
}

type scopedEinoTool struct {
	tool    Tool
	guard   *toolguard.Guard
	context ToolContext
	state   *executionState
	runtime *toolruntime.Runtime
}

func newScopedEinoTool(tool Tool, allowlist []string, toolContext ToolContext, state *executionState) (*scopedEinoTool, error) {
	adapter := &scopedEinoTool{tool: tool, context: toolContext, state: state,
		guard: toolguard.NewScoped(toolguard.Config{AllowedTools: allowlist})}
	runtime, err := toolruntime.New(toolruntime.Config{
		ToolName: tool.Name(), SourceType: toolruntime.SourceKnowledge, Timeout: tool.Timeout(),
		Operation: func(ctx context.Context, input any) (toolruntime.Result, error) {
			arguments, ok := input.(ToolArguments)
			if !ok {
				return toolruntime.Result{}, toolruntime.NewToolError(toolruntime.ErrorCodeInvalidArgument,
					tool.Name(), "tool arguments have an invalid shape", false, nil)
			}
			result, executeErr := tool.Execute(ctx, toolContext, arguments)
			if executeErr != nil {
				return toolruntime.Result{}, executeErr
			}
			return toolruntime.Result{Payload: map[string]any{"campus_result": result}}, nil
		},
	})
	if err != nil {
		return nil, err
	}
	adapter.runtime = runtime
	return adapter, nil
}

func (t *scopedEinoTool) Info(context.Context) (*schema.ToolInfo, error) {
	return &schema.ToolInfo{Name: t.tool.Name(), Desc: t.tool.Description(),
		ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
			"query":            {Type: schema.String, Required: true, Desc: "bounded lookup query"},
			"department_id":    {Type: schema.String, Required: true, Desc: "must equal the current department"},
			"requirement_keys": {Type: schema.Array, ElemInfo: &schema.ParameterInfo{Type: schema.String}, Desc: "requirements addressed by the lookup"},
			"limit":            {Type: schema.Integer, Desc: "bounded result limit"},
		})}, nil
}

func (t *scopedEinoTool) InvokableRun(ctx context.Context, argumentsJSON string, _ ...einotool.Option) (string, error) {
	started := time.Now()
	argumentsHash := hashArguments(argumentsJSON)
	if reason := t.state.budget.BeforeToolCall(ctx, t.tool.Name(), argumentsJSON); reason != "" {
		mapped := mapControlStop(reason)
		t.state.stop(mapped)
		run := ToolRun{Tool: t.tool.Name(), Status: toolStatusBlocked, Duration: time.Since(started),
			ArgumentsHash: argumentsHash, ErrorCode: string(mapped)}
		t.state.appendRun(run)
		return encodeToolObservation(false, "tool call blocked by execution budget", nil, string(mapped)), nil
	}
	arguments, err := decodeToolArguments(argumentsJSON)
	if err != nil {
		run := ToolRun{Tool: t.tool.Name(), Status: toolStatusBlocked, Duration: time.Since(started),
			ArgumentsHash: argumentsHash, ErrorCode: toolruntime.ErrorCodeInvalidArgument}
		t.state.appendRun(run)
		return encodeToolObservation(false, "tool arguments failed schema validation", nil, toolruntime.ErrorCodeInvalidArgument), nil
	}
	if arguments.DepartmentID != t.context.DepartmentID ||
		!containsDepartment(t.context.AllowedDepartments, arguments.DepartmentID) {
		t.state.stop(StopScopeDenied)
		run := ToolRun{Tool: t.tool.Name(), Status: toolStatusBlocked, Duration: time.Since(started),
			ArgumentsHash: argumentsHash, ErrorCode: string(StopScopeDenied)}
		t.state.appendRun(run)
		return encodeToolObservation(false, "tool department scope denied", nil, string(StopScopeDenied)), nil
	}
	validation := t.guard.Validate(ctx, t.tool.Name(), arguments)
	if !validation.Allowed {
		run := ToolRun{Tool: t.tool.Name(), Status: toolStatusBlocked, Duration: time.Since(started),
			ArgumentsHash: argumentsHash, ErrorCode: validation.Error.Code}
		t.state.appendRun(run)
		return encodeToolObservation(false, validation.Error.Message, nil, validation.Error.Code), nil
	}
	select {
	case t.state.toolSemaphore <- struct{}{}:
		defer func() { <-t.state.toolSemaphore }()
	case <-ctx.Done():
		return encodeToolObservation(false, "tool call cancelled", nil, string(StopCancelled)), nil
	}
	runtimeResult := t.runtime.Execute(ctx, arguments)
	if runtimeResult.Error != nil {
		t.state.stop(StopToolFailure)
		run := ToolRun{Tool: t.tool.Name(), Status: toolStatusFailed, Duration: time.Since(started),
			ArgumentsHash: argumentsHash, ErrorCode: runtimeResult.Error.Code}
		t.state.appendRun(run)
		return encodeToolObservation(false, runtimeResult.Error.Message, nil, runtimeResult.Error.Code), nil
	}
	result, ok := runtimeResult.Payload["campus_result"].(ToolResult)
	if !ok {
		run := ToolRun{Tool: t.tool.Name(), Status: toolStatusFailed, Duration: time.Since(started),
			ArgumentsHash: argumentsHash, ErrorCode: toolruntime.ErrorCodeInternal}
		t.state.appendRun(run)
		return encodeToolObservation(false, "tool returned an invalid result", nil, toolruntime.ErrorCodeInternal), nil
	}
	for index := range result.Evidence {
		result.Evidence[index].ToolName = t.tool.Name()
		if result.Evidence[index].ToolRunID == "" {
			result.Evidence[index].ToolRunID = t.context.TaskID + ":" + argumentsHash
		}
		if result.Evidence[index].ResultItemID == "" && result.Evidence[index].ResourceID == "" {
			result.Evidence[index].ResultItemID = fmt.Sprintf("item-%d", index+1)
		}
	}
	report, added, err := t.state.governToolEvidence(ctx, result.Evidence)
	if err != nil {
		run := ToolRun{Tool: t.tool.Name(), Status: toolStatusFailed, Duration: time.Since(started),
			ArgumentsHash: argumentsHash, ErrorCode: toolruntime.ErrorCodeInternal}
		t.state.appendRun(run)
		return encodeToolObservation(false, "tool evidence governance failed", nil, toolruntime.ErrorCodeInternal), nil
	}
	run := ToolRun{Tool: t.tool.Name(), Status: toolStatusSuccess, Duration: time.Since(started),
		ArgumentsHash: argumentsHash, EvidenceAdded: added}
	t.state.appendRun(run)
	return encodeToolObservation(true, result.Summary, report.ValidEvidence, ""), nil
}

func decodeToolArguments(encoded string) (ToolArguments, error) {
	var arguments ToolArguments
	decoder := json.NewDecoder(strings.NewReader(encoded))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&arguments); err != nil {
		return ToolArguments{}, err
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		if err == nil {
			err = fmt.Errorf("multiple JSON values are not allowed")
		}
		return ToolArguments{}, err
	}
	arguments.Query = strings.TrimSpace(arguments.Query)
	arguments.RequirementKeys = uniqueStrings(arguments.RequirementKeys)
	if arguments.Limit == 0 {
		arguments.Limit = defaultToolResultLimit
	}
	if err := validateToolArguments(arguments); err != nil {
		return ToolArguments{}, err
	}
	return arguments, nil
}

func validateToolArguments(arguments ToolArguments) error {
	if arguments.Query == "" {
		return fmt.Errorf("query is required")
	}
	if utf8.RuneCountInString(arguments.Query) > maxToolQueryRunes {
		return fmt.Errorf("query exceeds %d characters", maxToolQueryRunes)
	}
	if strings.TrimSpace(string(arguments.DepartmentID)) == "" {
		return fmt.Errorf("department_id is required")
	}
	if arguments.Limit < 1 || arguments.Limit > toolguard.DefaultConfig().MaxGenericLimit {
		return fmt.Errorf("limit exceeds the allowed range")
	}
	if len(arguments.RequirementKeys) > maxToolRequirementKeys {
		return fmt.Errorf("too many requirement keys")
	}
	for _, key := range arguments.RequirementKeys {
		if utf8.RuneCountInString(key) > maxToolRequirementRunes {
			return fmt.Errorf("requirement key exceeds %d characters", maxToolRequirementRunes)
		}
	}
	return nil
}

func encodeToolObservation(success bool, summary string, governed []campusevidence.GovernedEvidence, errorCode string) string {
	type observationEvidence struct {
		ID      campusevidence.EvidenceID `json:"id"`
		Title   string                    `json:"title"`
		Content string                    `json:"content"`
	}
	items := make([]observationEvidence, 0, len(governed))
	for _, item := range governed {
		if item.SourceType != campusevidence.SourceTool || !item.Citable {
			continue
		}
		items = append(items, observationEvidence{ID: item.ID, Title: item.Title, Content: item.Content})
	}
	encoded, _ := json.Marshal(map[string]any{"success": success, "summary": strings.TrimSpace(summary),
		"governed_evidence": items, "error_code": errorCode})
	return string(encoded)
}

func hashArguments(arguments string) string {
	fingerprint := control.ToolCallFingerprint("campus", arguments)
	sum := sha256.Sum256([]byte(fingerprint))
	return hex.EncodeToString(sum[:8])
}

func mapControlStop(reason control.StopReason) StopReason {
	switch reason {
	case control.StopReasonMaxStepsReached:
		return StopMaxSteps
	case control.StopReasonToolBudgetExceeded:
		return StopMaxToolCalls
	case control.StopReasonRepeatedToolCall:
		return StopDuplicateTool
	case control.StopReasonTimeout:
		return StopTimeout
	case control.StopReasonToolFailure:
		return StopToolFailure
	default:
		return StopInternalError
	}
}

var _ einotool.InvokableTool = (*scopedEinoTool)(nil)
