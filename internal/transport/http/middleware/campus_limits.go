package middleware

import (
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/transport/http/compat"
)

type requestWindow struct {
	start         time.Time
	count, active int
}

// CampusLimits provides bounded per-instance admission control. Ingress can
// enforce a deployment-wide quota when multiple API instances are used.
type CampusLimits struct {
	mu      sync.Mutex
	windows map[string]*requestWindow
	active  int
	now     func() time.Time
}

func NewCampusLimits() *CampusLimits {
	return &CampusLimits{windows: map[string]*requestWindow{}, now: time.Now}
}

func (l *CampusLimits) enter(key string, limit int, chat bool) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	for k, v := range l.windows {
		if v.active == 0 && now.Sub(v.start) >= time.Minute {
			delete(l.windows, k)
		}
	}
	window := l.windows[key]
	if window == nil {
		if len(l.windows) >= 10000 {
			return false
		}
		window = &requestWindow{start: now}
		l.windows[key] = window
	}
	if now.Sub(window.start) >= time.Minute {
		window.start, window.count = now, 0
	}
	if window.count >= limit {
		return false
	}
	window.count++
	if chat && (window.active >= 2 || l.active >= 32) {
		return false
	}
	if chat {
		window.active++
		l.active++
	}
	return true
}
func (l *CampusLimits) leave(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if window := l.windows[key]; window != nil && window.active > 0 {
		window.active--
		l.active--
	}
}
func rejectLimit(c *gin.Context) {
	c.Header("Retry-After", "60")
	compat.Error(c, http.StatusTooManyRequests, "Too many requests. Please try again shortly.")
}
func (l *CampusLimits) Login(c *gin.Context) {
	if !l.enter("login:"+c.ClientIP(), 10, false) {
		rejectLimit(c)
		return
	}
	c.Next()
}
func (l *CampusLimits) Chat(c *gin.Context) {
	p, err := auth.PrincipalFromContext(c.Request.Context())
	if err != nil {
		compat.DomainError(c, err)
		return
	}
	key := "chat:" + p.UserID
	if !l.enter(key, 20, true) {
		rejectLimit(c)
		return
	}
	defer l.leave(key)
	c.Next()
}
