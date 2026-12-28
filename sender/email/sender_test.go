package email

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/ainsleyclark/go-mail/mail"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/demdxx/sendmsg"
	"github.com/demdxx/sendmsg/attach"
)

var _ sendmsg.Attach = (*attach.IO)(nil)

type plainMailer struct{ sent []*mail.Transmission }

func (m *plainMailer) Send(t *mail.Transmission) (mail.Response, error) {
	m.sent = append(m.sent, t)
	return mail.Response{}, nil
}

type ctxMailer struct {
	plainMailer
	ctx context.Context
}

func (m *ctxMailer) SendContext(ctx context.Context, t *mail.Transmission) (mail.Response, error) {
	m.ctx = ctx
	return m.Send(t)
}

func TestSenderContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	plain, withCtx := &plainMailer{}, &ctxMailer{}
	plainSender, err := New(WithMailer(plain))
	require.NoError(t, err)
	ctxSender, err := New(WithMailer(withCtx))
	require.NoError(t, err)

	require.NoError(t, plainSender.Send(ctx, &sendmsg.DefaultMessage{}))
	require.NoError(t, ctxSender.Send(ctx, &sendmsg.DefaultMessage{}))
	assert.Equal(t, ctx, withCtx.ctx)

	cancel()
	assert.ErrorIs(t, plainSender.Send(ctx, &sendmsg.DefaultMessage{}), context.Canceled)
	assert.Len(t, plain.sent, 1)
}

func TestBuiltInDriversSupportContext(t *testing.T) {
	for _, driver := range []string{"smtp", "mailgun"} {
		sender, err := New(WithConfig(driver, &Config{
			URL: "localhost", APIKey: "key", Domain: "example.com", Password: "password",
			FromAddress: "from@example.com", FromName: "Mailer",
		}))
		require.NoError(t, err)
		assert.Implements(t, (*ContextMailer)(nil), sender.mailer, driver)
	}
}

func TestSenderAttachReader(t *testing.T) {
	mailer := &plainMailer{}
	sender, err := New(WithMailer(mailer))
	require.NoError(t, err)

	msg := &sendmsg.DefaultMessage{Attaches: []sendmsg.Attach{
		attach.NewIO("a.txt", "text/plain", strings.NewReader("content")),
	}}
	// The content is available for every sender
	for range 2 {
		require.NoError(t, sender.Send(context.Background(), msg))
	}
	require.Len(t, mailer.sent, 2)
	assert.Equal(t, "content", string(mailer.sent[1].Attachments[0].Bytes))

	errRead := errors.New("read failed")
	msg.Attaches = []sendmsg.Attach{attach.NewIO("a.txt", "text/plain", iotest.ErrReader(errRead))}
	assert.ErrorIs(t, sender.Send(context.Background(), msg), errRead)
	assert.Len(t, mailer.sent, 2)
}
