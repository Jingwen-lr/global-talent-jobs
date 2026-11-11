// Package mail sends transactional email.
package mail

import (
	"context"
	"log/slog"
)

// Mailer sends one plain-text email.
type Mailer interface {
	Send(ctx context.Context, to, subject, body string) error
}

// LogMailer logs messages instead of sending them (local development).
type LogMailer struct{ Log *slog.Logger }

func (m LogMailer) Send(_ context.Context, to, subject, body string) error {
	m.Log.Info("email (not sent)", "to", to, "subject", subject, "body", body)
	return nil
}
