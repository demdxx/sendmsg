package email

import (
	"context"
	"fmt"

	"github.com/ainsleyclark/go-mail/mail"

	"github.com/demdxx/sendmsg"
)

// Sender implements sendmsg.Sender interface for email
type Sender struct {
	mailer mail.Mailer

	driver         string
	defaultVars    map[string]any
	defaultHeaders map[string]string
}

// New creates new email sender
func New(opts ...Option) (*Sender, error) {
	var o Options
	for _, opt := range opts {
		opt(&o)
	}
	mailer, err := o.Mailer()
	if err != nil {
		return nil, err
	}
	return &Sender{
		driver:         o.driver,
		mailer:         mailer,
		defaultVars:    o.vars,
		defaultHeaders: o.headers,
	}, nil
}

// Send sends message to the target.
//
// The context can interrupt sending only if the mailer implements ContextMailer,
// otherwise it is checked before sending.
func (s *Sender) Send(ctx context.Context, message sendmsg.Message) error {
	tx, err := s.transmitionFromMessage(ctx, message)
	if err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if mailer, ok := s.mailer.(ContextMailer); ok {
		_, err = mailer.SendContext(ctx, tx)
	} else {
		_, err = s.mailer.Send(tx)
	}
	return err
}

func (s *Sender) transmitionFromMessage(ctx context.Context, message sendmsg.Message) (*mail.Transmission, error) {
	subject, err := message.GetSubject(ctx, s.defaultVars)
	if err != nil {
		return nil, err
	}
	htmlText, err := message.GetHTML(ctx, s.defaultVars)
	if err != nil {
		return nil, err
	}
	plainText, err := message.GetPlainText(ctx, s.defaultVars)
	if err != nil {
		return nil, err
	}
	tx := &mail.Transmission{
		Recipients: message.GetRecipients(),
		CC:         message.GetCC(),
		BCC:        message.GetBCC(),
		Subject:    subject,
		HTML:       htmlText,
		PlainText:  plainText,
		Headers:    s.defaultHeaders,
	}
	for _, attach := range message.GetAttaches() {
		content := attach.Content()
		// Streamed attachments can fail while reading
		if reader, ok := attach.(interface{ Err() error }); ok {
			if err := reader.Err(); err != nil {
				return nil, fmt.Errorf("read attachment %q: %w", attach.Name(), err)
			}
		}
		tx.Attachments = append(tx.Attachments, mail.Attachment{
			Filename: attach.Name(),
			Bytes:    content,
		})
	}
	return tx, nil
}
