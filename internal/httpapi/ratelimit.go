package httpapi

import (
	"net/http"
	"sync"
	"time"
)

type window struct {
	start time.Time
	count int
}

// rateLimiter is a fixed-window limiter keyed by bucket name and subject.
type rateLimiter struct {
	mu      sync.Mutex
	windows map[string]*window
	lastGC  time.Time
}

func newRateLimiter() *rateLimiter {
	return &rateLimiter{windows: map[string]*window{}, lastGC: time.Now()}
}

// allow reports whether the subject may proceed and the reset delay.
func (l *rateLimiter) allow(bucket, subject string, limit int, per time.Duration) (bool, time.Duration) {
	if limit <= 0 {
		return true, 0
	}
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	if now.Sub(l.lastGC) > 10*time.Minute {
		for k, w := range l.windows {
			if now.Sub(w.start) > time.Hour {
				delete(l.windows, k)
			}
		}
		l.lastGC = now
	}
	key := bucket + "\x00" + subject
	w, ok := l.windows[key]
	if !ok || now.Sub(w.start) >= per {
		l.windows[key] = &window{start: now, count: 1}
		return true, per
	}
	if w.count >= limit {
		return false, per - now.Sub(w.start)
	}
	w.count++
	return true, per - now.Sub(w.start)
}

func ipKey(r *http.Request) string {
	return r.RemoteAddr
}

func userKey(r *http.Request) string {
	if sw := sessionFrom(r.Context()); sw != nil && sw.User != nil {
		return sw.User.ID
	}
	return ipKey(r)
}

func ciKey(r *http.Request) string {
	return r.RemoteAddr
}

// middlewareRate enforces a per-subject limit.
func (s *Server) middlewareRate(bucket string, limit int, per time.Duration, key func(*http.Request) string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ok, wait := s.limiter.allow(bucket, key(r), limit, per)
			if !ok {
				secs := int(wait.Seconds())
				if secs < 1 {
					secs = 1
				}
				w.Header().Set("Retry-After", itoa(secs))
				respondError(w, r, rateLimited())
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
