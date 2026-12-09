package account

import (
	"testing"
	"time"
)

func TestGraceDefault(t *testing.T) {
	s := &Service{}
	if s.grace() != 14*24*time.Hour {
		t.Fatalf("default grace = %v", s.grace())
	}
	s.GraceDays = 7
	if s.grace() != 7*24*time.Hour {
		t.Fatalf("grace = %v", s.grace())
	}
}
