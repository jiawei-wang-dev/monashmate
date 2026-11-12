package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sort"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	graph "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/graph"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/learning"
)

type campusGraphStub struct {
	calls  atomic.Int64
	result func(graph.Request) graph.CampusFinalResult
	last   graph.Request
	mu     sync.Mutex
}

func (s *campusGraphStub) Run(_ context.Context, request graph.Request) (graph.CampusFinalResult, error) {
	s.calls.Add(1)
	s.mu.Lock()
	s.last = request
	s.mu.Unlock()
	return s.result(request), nil
}

type hitlRecorderStub struct{ calls atomic.Int64 }

func (s *hitlRecorderStub) CreateFromResult(context.Context, auth.Principal, graph.CampusFinalResult) (learning.HITLCase, error) {
	s.calls.Add(1)
	return learning.HITLCase{ID: "hitl"}, nil
}

func campusChatRouter(handler *CampusChat, principal auth.Principal) *gin.Engine {
	router := gin.New()
	router.POST("/campus-chat", func(c *gin.Context) {
		c.Request = c.Request.WithContext(auth.ContextWithPrincipal(c.Request.Context(), principal))
		handler.Handle(c)
	})
	return router
}

func TestCampusChatUsesAuthenticatedScopeAndSanitizesHITL(t *testing.T) {
	gin.SetMode(gin.TestMode)
	executor := &campusGraphStub{result: func(request graph.Request) graph.CampusFinalResult {
		return graph.CampusFinalResult{TraceID: "secret-trace", SessionID: request.SessionID, Outcome: graph.OutcomeHITL,
			DepartmentIDs: []fact.DepartmentID{fact.DepartmentJWC}, HITL: &graph.HITLResult{Reason: "conflict", ConflictSummary: "internal"}}
	}}
	recorder := &hitlRecorderStub{}
	principal := auth.Principal{UserID: "student", Role: auth.RoleStudent,
		DepartmentScope: auth.NewDepartmentScope(false, []fact.DepartmentID{fact.DepartmentJWC})}
	router := campusChatRouter(NewCampusChat(executor, recorder), principal)
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/campus-chat", bytes.NewBufferString(`{"query":"policy","session_id":"s","dept_ids":["dept_jwc"]}`))
	request.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK || recorder.calls.Load() != 1 || executor.last.Principal.UserID != principal.UserID {
		t.Fatalf("status=%d calls=%d request=%#v body=%s", response.Code, recorder.calls.Load(), executor.last, response.Body.String())
	}
	var envelope struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.Data["answer"] != "This question has been referred for human review." || envelope.Data["hitl"] != nil || envelope.Data["trace_id"] != nil {
		t.Fatalf("unsafe HITL response=%s", response.Body.String())
	}
}

func TestCampusChatRejectsOutOfScopeAndOversizedQuery(t *testing.T) {
	executor := &campusGraphStub{result: func(request graph.Request) graph.CampusFinalResult { return graph.CampusFinalResult{} }}
	principal := auth.Principal{UserID: "student", Role: auth.RoleStudent,
		DepartmentScope: auth.NewDepartmentScope(false, []fact.DepartmentID{fact.DepartmentJWC})}
	router := campusChatRouter(NewCampusChat(executor, nil), principal)
	for name, body := range map[string]string{
		"scope": `{"query":"policy","dept_ids":["dept_cws"]}`,
		"size":  `{"query":"` + string(bytes.Repeat([]byte("x"), maxCampusQueryBytes+1)) + `"}`,
	} {
		t.Run(name, func(t *testing.T) {
			response := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodPost, "/campus-chat", bytes.NewBufferString(body))
			request.Header.Set("Content-Type", "application/json")
			router.ServeHTTP(response, request)
			if response.Code != http.StatusForbidden && response.Code != http.StatusBadRequest {
				t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
			}
		})
	}
	if executor.calls.Load() != 0 {
		t.Fatalf("out-of-bound requests reached graph: %d", executor.calls.Load())
	}
}

func TestCampusChatDeterministicConcurrentLoad(t *testing.T) {
	executor := &campusGraphStub{result: func(request graph.Request) graph.CampusFinalResult {
		return graph.CampusFinalResult{SessionID: request.SessionID, Outcome: graph.OutcomeAnswered, Answer: "ok",
			DepartmentIDs: []fact.DepartmentID{fact.DepartmentJWC}, Verification: graph.VerificationResult{Passed: true}}
	}}
	principal := auth.Principal{UserID: "load-user", Role: auth.RoleStudent,
		DepartmentScope: auth.NewDepartmentScope(false, []fact.DepartmentID{fact.DepartmentJWC})}
	router := campusChatRouter(NewCampusChat(executor, nil), principal)
	const total, concurrency = 400, 16
	latencies := make([]time.Duration, total)
	var failures atomic.Int64
	semaphore := make(chan struct{}, concurrency)
	var group sync.WaitGroup
	started := time.Now()
	for index := 0; index < total; index++ {
		index := index
		group.Add(1)
		go func() {
			defer group.Done()
			semaphore <- struct{}{}
			defer func() { <-semaphore }()
			begin := time.Now()
			response := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodPost, "/campus-chat", bytes.NewBufferString(`{"query":"policy","session_id":"load","dept_ids":["dept_jwc"]}`))
			request.Header.Set("Content-Type", "application/json")
			router.ServeHTTP(response, request)
			latencies[index] = time.Since(begin)
			if response.Code != http.StatusOK {
				failures.Add(1)
			}
		}()
	}
	group.Wait()
	elapsed := time.Since(started)
	sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
	percentile := func(value float64) time.Duration { return latencies[int(float64(total-1)*value)] }
	t.Logf("deterministic_handler total=%d concurrency=%d rps=%.1f p50=%s p95=%s p99=%s errors=%d model_latency_excluded=true",
		total, concurrency, float64(total)/elapsed.Seconds(), percentile(.50), percentile(.95), percentile(.99), failures.Load())
	if failures.Load() != 0 || executor.calls.Load() != total {
		t.Fatalf("failures=%d calls=%d", failures.Load(), executor.calls.Load())
	}
}
