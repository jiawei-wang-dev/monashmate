package httptransport

import (
	"log/slog"
	"mime"
	"net/http"
	"path"
	"strings"

	"github.com/gin-gonic/gin"
	campusauth "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/transport/http/handler"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/transport/http/middleware"
	webui "github.com/jiawei-wang-dev/WatchOps-Lite/web"
)

type RouterDependencies struct {
	CampusOnly                 bool
	Chat                       handler.ChatExecutor
	MultiAgent                 handler.MultiAgentExecutor
	Knowledge                  handler.KnowledgeExecutor
	Feedback                   handler.FeedbackExecutor
	Eval                       handler.EvalExecutor
	Metrics                    http.Handler
	CampusAuth                 *campusauth.Service
	Departments                handler.DepartmentExecutor
	CampusDocuments            handler.CampusDocumentExecutor
	CampusMaxDocumentBytes     int64
	CampusFeedback             handler.CampusFeedbackExecutor
	CampusFeedbackCutover      bool
	CampusReview               handler.CampusReviewExecutor
	CampusHITL                 handler.CampusHITLExecutor
	CampusHITLRecorder         handler.CampusHITLRecorder
	CampusChat                 handler.CampusChatExecutor
	CampusConversation         handler.CampusConversationExecutor
	CampusConversationRecorder handler.CampusConversationRecorder
	CampusMemory               handler.CampusMemoryExecutor
	CampusPortal               handler.CampusPortalExecutor
	CampusReadiness            handler.CampusReadinessExecutor
}

func NewRouter(logger *slog.Logger, serviceName string, dependencies RouterDependencies) *gin.Engine {
	router := gin.New()
	// Client IP is not part of authorization and no forwarded headers are
	// trusted by default. A platform-specific ingress allowlist must be an
	// explicit deployment decision.
	if err := router.SetTrustedProxies(nil); err != nil {
		panic("disable trusted proxies: " + err.Error())
	}
	router.Use(
		middleware.SecurityHeaders(),
		middleware.RequestLogger(logger),
		middleware.TraceRequests(),
		middleware.Recover(logger),
	)

	healthHandler := handler.NewHealth(serviceName)
	router.GET("/healthz", healthHandler.Handle)
	readinessHandler := handler.NewCampusReadiness(dependencies.CampusReadiness)
	router.GET("/readyz", readinessHandler.Handle)
	router.GET("/releasez", readinessHandler.Release)
	if !dependencies.CampusOnly {
		router.GET("/", serveConsoleIndex)
		router.GET("/web/*filepath", serveConsoleAsset)
	}
	if dependencies.Metrics != nil {
		router.GET("/metrics", gin.WrapH(dependencies.Metrics))
	}

	api := router.Group("/api/v1")
	campusHandler := handler.NewCampus(dependencies.CampusAuth, dependencies.Departments)
	limits := middleware.NewCampusLimits()
	api.POST("/auth/login", limits.Login, campusHandler.Login)
	campusAuthentication := middleware.CampusAuthentication(logger, dependencies.CampusAuth)
	api.GET("/auth/me", campusAuthentication, campusHandler.Me)
	api.GET("/departments", campusAuthentication, campusHandler.ListDepartments)
	api.POST(
		"/departments",
		campusAuthentication,
		middleware.RequireRoles(campusauth.RoleSystemAdmin),
		campusHandler.CreateDepartment,
	)
	documentHandler := handler.NewCampusDocument(dependencies.CampusDocuments, dependencies.CampusMaxDocumentBytes)
	documents := api.Group("/documents", campusAuthentication,
		middleware.RequireRoles(campusauth.RoleDepartmentAdmin, campusauth.RoleSystemAdmin))
	documents.GET("", documentHandler.List)
	documents.GET("/:id", documentHandler.Get)
	documents.GET("/:id/versions", documentHandler.Versions)
	documents.POST("/upload", documentHandler.Upload)
	documents.GET("/jobs/:job_id", documentHandler.Job)
	documents.POST("/:id/status", documentHandler.UpdateStatus)
	if dependencies.CampusMemory != nil {
		memories := handler.NewCampusMemory(dependencies.CampusMemory)
		api.GET("/memory/me", campusAuthentication, memories.List)
		api.POST("/memory/me", campusAuthentication, memories.Put)
		api.DELETE("/memory/me/:id", campusAuthentication, memories.Delete)
	}

	chatHandler := handler.NewChat(dependencies.Chat)
	if dependencies.CampusChat != nil {
		api.POST("/chat", campusAuthentication, limits.Chat, handler.NewCampusChat(dependencies.CampusChat, dependencies.CampusHITLRecorder, dependencies.CampusConversationRecorder).Handle)
		if dependencies.CampusConversation != nil {
			conversations := handler.NewCampusConversation(dependencies.CampusConversation)
			api.GET("/chat/sessions", campusAuthentication, conversations.List)
			api.GET("/chat/:session_id/messages", campusAuthentication, conversations.Messages)
			api.GET("/chat/:session_id/history", campusAuthentication, conversations.History)
			api.DELETE("/chat/:session_id", campusAuthentication, conversations.Delete)
		}
	} else if dependencies.CampusOnly {
		api.POST("/chat", campusAuthentication, limits.Chat, func(c *gin.Context) {
			c.JSON(http.StatusServiceUnavailable, gin.H{"code": http.StatusServiceUnavailable, "message": "campus chat unavailable"})
		})
	} else {
		api.POST("/chat", chatHandler.Handle)
	}
	if !dependencies.CampusOnly {
		api.POST("/chat/stream", chatHandler.Stream)
		multiAgentHandler := handler.NewMultiAgent(dependencies.MultiAgent)
		api.POST("/chat/multi-agent", multiAgentHandler.Handle)
		api.POST("/chat/multi-agent/stream", multiAgentHandler.Stream)
		api.GET("/chat/history", chatHandler.GetHistory)
		api.DELETE("/chat/history", chatHandler.ClearHistory)

		knowledgeHandler := handler.NewKnowledge(dependencies.Knowledge)
		knowledgeAPI := api.Group("/knowledge")
		knowledgeAPI.POST("/documents", knowledgeHandler.Ingest)
		knowledgeAPI.POST("/search", knowledgeHandler.Search)
		knowledgeAPI.GET("/documents/:id", knowledgeHandler.GetDocument)

	}
	feedbackHandler := handler.NewFeedback(dependencies.Feedback)
	if dependencies.CampusFeedbackCutover {
		campusFeedback := handler.NewCampusFeedback(dependencies.CampusFeedback)
		api.POST("/feedback", campusAuthentication, campusFeedback.Create)
		api.POST("/feedback/implicit", campusAuthentication, campusFeedback.CreateImplicit)
	} else if !dependencies.CampusOnly {
		api.POST("/feedback", feedbackHandler.Create)
	}
	if !dependencies.CampusOnly {
		api.GET("/feedback/:id", feedbackHandler.Get)
	}
	if dependencies.CampusReview != nil {
		review := handler.NewCampusReview(dependencies.CampusReview)
		adminReview := api.Group("/admin/candidates", campusAuthentication,
			middleware.RequireRoles(campusauth.RoleSystemAdmin))
		adminReview.GET("", review.List)
		adminReview.POST("/:id/approve", review.Approve)
		adminReview.POST("/:id/reject", review.Reject)
	}
	if dependencies.CampusHITL != nil {
		hitl := handler.NewCampusHITL(dependencies.CampusHITL)
		adminHITL := api.Group("/admin/hitl", campusAuthentication,
			middleware.RequireRoles(campusauth.RoleSystemAdmin))
		adminHITL.GET("", hitl.List)
		adminHITL.GET("/:id", hitl.Get)
		adminHITL.POST("/:id/review", hitl.Review)
		adminHITL.POST("/:id/resolve", hitl.Resolve)
	}
	if dependencies.CampusPortal != nil {
		portal := handler.NewCampusPortal(dependencies.CampusPortal)
		adminPortal := api.Group("/admin", campusAuthentication,
			middleware.RequireRoles(campusauth.RoleDepartmentAdmin, campusauth.RoleSystemAdmin))
		adminPortal.GET("/dashboard", portal.Dashboard)
		adminPortal.GET("/agents", portal.Agents)
		adminGlobal := api.Group("/admin", campusAuthentication,
			middleware.RequireRoles(campusauth.RoleSystemAdmin))
		adminGlobal.GET("/system-insights", portal.Insights)
		adminGlobal.GET("/learning/feedback/:id", portal.LoopFeedback)
		adminGlobal.POST("/learning/feedback/:id/replay", portal.LoopFeedback)
		adminGlobal.GET("/learning/candidates/:id", portal.LoopCandidate)
		adminGlobal.POST("/learning/actions", portal.LoopAction)
		adminGlobal.GET("/hitl/:id/trace", portal.HITLTrace)
		adminGlobal.GET("/hitl/:id/evidence/:evidence_id", portal.HITLEvidence)
	}

	if !dependencies.CampusOnly {
		evalHandler := handler.NewEval(dependencies.Eval)
		api.POST("/eval/cases", evalHandler.Create)
		api.GET("/eval/cases", evalHandler.List)
		api.POST("/eval/runs", evalHandler.CreateRun)
		api.GET("/eval/runs/:id", evalHandler.GetRun)
		api.GET("/eval/runs/:id/results", evalHandler.ListRunResults)

	}
	return router
}

func serveConsoleIndex(c *gin.Context) {
	serveEmbeddedConsoleFile(c, "index.html", "text/html; charset=utf-8")
}

func serveConsoleAsset(c *gin.Context) {
	filePath := strings.TrimPrefix(c.Param("filepath"), "/")
	filePath = path.Clean(filePath)
	if filePath == "." || strings.HasPrefix(filePath, "../") {
		c.Status(http.StatusNotFound)
		return
	}
	contentType := mime.TypeByExtension(path.Ext(filePath))
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	serveEmbeddedConsoleFile(c, filePath, contentType)
}

func serveEmbeddedConsoleFile(c *gin.Context, filePath, contentType string) {
	content, err := webui.Files.ReadFile(filePath)
	if err != nil {
		c.Status(http.StatusNotFound)
		return
	}
	c.Header("Cache-Control", "no-cache")
	c.Data(http.StatusOK, contentType, content)
}
