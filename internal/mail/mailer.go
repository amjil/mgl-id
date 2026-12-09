package mail

import (
	"context"
	"fmt"
	"log/slog"
)

// Message is a simple outbound email.
type Message struct {
	To      string
	Subject string
	Body    string
}

// Mailer sends email messages.
type Mailer interface {
	Send(ctx context.Context, msg Message) error
}

// LogMailer logs messages instead of sending (dev default).
type LogMailer struct{}

func (LogMailer) Send(ctx context.Context, msg Message) error {
	slog.Info("mail", "to", msg.To, "subject", msg.Subject, "body", msg.Body)
	return nil
}

// PasswordResetBody builds a plain-text reset email body.
func PasswordResetBody(issuer, token string) string {
	link := fmt.Sprintf("%s/password/reset?token=%s", issuer, token)
	return fmt.Sprintf("Reset your mgl-id password:\n\n%s\n\nThis link expires in 1 hour.\n", link)
}

// EmailVerificationBody builds a plain-text email verification body.
func EmailVerificationBody(issuer, token string) string {
	link := fmt.Sprintf("%s/account/verify-email?token=%s", issuer, token)
	return fmt.Sprintf("Verify your mgl-id email:\n\n%s\n\nThis link expires in 24 hours.\n", link)
}
