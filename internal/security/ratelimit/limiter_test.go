package ratelimit

import (
	"testing"
	"time"
)

func TestCheckFixedWindow(t *testing.T) {
	l := New()
	for i := 0; i < 3; i++ {
		if err := l.Check("t", 3, time.Minute); err != nil {
			t.Fatalf("unexpected limit at %d: %v", i+1, err)
		}
	}
	if err := l.Check("t", 3, time.Minute); err != ErrLimited {
		t.Fatalf("want ErrLimited, got %v", err)
	}
}
