package ratelimit

import (
	"errors"
	"sync"
	"time"
)

// ErrLimited is returned when a bucket exceeds its fixed-window quota.
var ErrLimited = errors.New("rate limited")

type entry struct {
	count     int
	expiresAt int64
}

// Limiter is an in-process fixed-window rate limiter (single-instance).
type Limiter struct {
	mu      sync.Mutex
	buckets map[string]entry
}

// Default is the process-wide limiter used by HTTP handlers.
var Default = New()

func New() *Limiter {
	l := &Limiter{buckets: make(map[string]entry)}
	go l.sweepLoop()
	return l
}

// Check increments the bucket and returns ErrLimited when over limit.
func (l *Limiter) Check(bucket string, limit int, window time.Duration) error {
	if limit <= 0 {
		return nil
	}
	if window <= 0 {
		window = time.Minute
	}
	now := time.Now().UnixMilli()
	winMs := window.Milliseconds()
	windowID := now / winMs
	key := bucket + "|" + itoa(windowID)
	expiresAt := (windowID + 1) * winMs

	l.mu.Lock()
	defer l.mu.Unlock()
	e := l.buckets[key]
	if e.expiresAt != expiresAt {
		e = entry{count: 0, expiresAt: expiresAt}
	}
	e.count++
	l.buckets[key] = e
	if e.count > limit {
		return ErrLimited
	}
	return nil
}

func (l *Limiter) Reset() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.buckets = make(map[string]entry)
}

func (l *Limiter) sweepLoop() {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for range t.C {
		l.sweep(time.Now().UnixMilli())
	}
}

func (l *Limiter) sweep(now int64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for k, e := range l.buckets {
		if e.expiresAt < now {
			delete(l.buckets, k)
		}
	}
}

func itoa(n int64) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
