// Package mail sends transactional email.
package mail

import "context"

type Mailer interface {
	Send(ctx context.Context, to, subject, body string) error
}
