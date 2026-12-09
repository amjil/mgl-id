package worker

import (
	"context"

	"github.com/amjil/mgl-id/internal/mail"
	"github.com/riverqueue/river"
)

const QueueMailers = "mailers"

// DeliverEmailArgs is a River job that sends one outbound email.
type DeliverEmailArgs struct {
	To       string `json:"to"`
	Subject  string `json:"subject"`
	TextBody string `json:"text_body"`
}

func (DeliverEmailArgs) Kind() string { return "deliver_email" }

func (DeliverEmailArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{
		Queue:       QueueMailers,
		MaxAttempts: 5,
	}
}

// DeliverEmailWorker sends mail via the configured Mailer.
type DeliverEmailWorker struct {
	river.WorkerDefaults[DeliverEmailArgs]
	Mailer mail.Mailer
}

func (w *DeliverEmailWorker) Work(ctx context.Context, job *river.Job[DeliverEmailArgs]) error {
	return w.Mailer.Send(ctx, mail.Message{
		To:      job.Args.To,
		Subject: job.Args.Subject,
		Body:    job.Args.TextBody,
	})
}
