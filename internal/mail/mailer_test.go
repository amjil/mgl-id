package mail

import (
	"strings"
	"testing"
)

func TestNew_DefaultsToLog(t *testing.T) {
	m := New(SMTPConfig{})
	if _, ok := m.(LogMailer); !ok {
		t.Fatalf("want LogMailer, got %T", m)
	}
}

func TestNew_SMTPWhenHostSet(t *testing.T) {
	m := New(SMTPConfig{Host: "smtp.example.com"})
	sm, ok := m.(SMTPMailer)
	if !ok {
		t.Fatalf("want SMTPMailer, got %T", m)
	}
	if sm.Cfg.Port != 587 {
		t.Fatalf("default port = %d", sm.Cfg.Port)
	}
	if sm.Cfg.From != "noreply@id.amjil.net" {
		t.Fatalf("from = %q", sm.Cfg.From)
	}
}

func TestPasswordResetBody(t *testing.T) {
	body := PasswordResetBody("http://id.test", "tok")
	if !strings.Contains(body, "http://id.test/password/reset?token=tok") {
		t.Fatalf("body=%q", body)
	}
}
