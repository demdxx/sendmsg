package sendmsg

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
)

type senderFunc func(ctx context.Context, message Message) error

func (f senderFunc) Send(ctx context.Context, message Message) error { return f(ctx, message) }

func TestDefaultMessangerSend(t *testing.T) {
	var (
		calls      []string
		errA, errC = errors.New("a failed"), errors.New("c failed")
		sender     = func(name string, err error) Sender {
			return senderFunc(func(context.Context, Message) error {
				calls = append(calls, name)
				return err
			})
		}
		messanger = NewDefaultMessanger(nil).
				RegisterSender("c", sender("c", errC)).
				RegisterSender("b", sender("b", nil)).
				RegisterSender("a", sender("a", errA))
		message = WithMessage(&DefaultMessage{})
	)

	err := messanger.Send(context.Background(), message)
	assert.Equal(t, []string{"a", "b", "c"}, calls)
	assert.ErrorIs(t, err, errA)
	assert.ErrorIs(t, err, errC)
	assert.ErrorContains(t, err, `sender "a"`)

	calls = nil
	assert.NoError(t, messanger.Send(context.Background(), message, WithSender("b")))
	assert.Equal(t, []string{"b"}, calls)
	assert.ErrorIs(t, messanger.Send(context.Background(), message, WithSender("x")), ErrMessageNotSent)

	calls = nil
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	assert.ErrorIs(t, messanger.Send(ctx, message), context.Canceled)
	assert.Empty(t, calls)
}
