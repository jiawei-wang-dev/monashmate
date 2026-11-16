package middleware

import (
	"testing"
	"time"
)

func TestCampusLimitsBoundRequestsAndReleaseSlots(t *testing.T) {
	l := NewCampusLimits()
	now := time.Now()
	l.now = func() time.Time { return now }
	for i := 0; i < 10; i++ {
		if !l.enter("login:ip", 10, false) {
			t.Fatal("early rejection")
		}
	}
	if l.enter("login:ip", 10, false) {
		t.Fatal("login limit bypassed")
	}
	now = now.Add(time.Minute)
	if !l.enter("login:ip", 10, false) {
		t.Fatal("window did not reset")
	}
	if !l.enter("chat:u", 20, true) || !l.enter("chat:u", 20, true) || l.enter("chat:u", 20, true) {
		t.Fatal("user concurrency not bounded")
	}
	l.leave("chat:u")
	if !l.enter("chat:u", 20, true) {
		t.Fatal("slot not released")
	}
}
