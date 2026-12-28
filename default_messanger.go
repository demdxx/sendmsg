package sendmsg

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"github.com/demdxx/sendmsg/template"
)

// DefaultMessanger implements sendmsg.Messanger interface
type DefaultMessanger struct {
	templateStore template.Storage
	senders       map[string]Sender
}

// NewDefaultMessanger creates new messanger
func NewDefaultMessanger(tmplStorage template.Storage) *DefaultMessanger {
	return &DefaultMessanger{
		templateStore: tmplStorage,
		senders:       make(map[string]Sender),
	}
}

// RegisterSender registers new sender
func (m *DefaultMessanger) RegisterSender(name string, sender Sender) *DefaultMessanger {
	m.senders[name] = sender
	return m
}

// Send sends the message to all allowed senders in the order of their names.
//
// An error of one sender doesn't stop the others, all errors are joined and can
// be checked with errors.Is and errors.As. When the context is done the remaining
// senders are skipped.
func (m *DefaultMessanger) Send(ctx context.Context, opts ...SendOption) error {
	if len(m.senders) == 0 {
		return ErrNoSenders
	}
	options := &SendOptions{}
	for _, opt := range opts {
		opt(options)
	}
	message, err := options.getMessage(ctx, m.templateStore)
	if err != nil {
		return err
	}
	names := make([]string, 0, len(m.senders))
	for name := range m.senders {
		if options.IsAllowed(name) {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return ErrMessageNotSent
	}
	sort.Strings(names)

	var errs []error
	for _, name := range names {
		err := ctx.Err()
		if err == nil {
			err = m.senders[name].Send(ctx, message)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("sender %q: %w", name, err))
		}
	}
	return errors.Join(errs...)
}
