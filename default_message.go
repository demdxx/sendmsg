package sendmsg

import (
	"context"

	"github.com/demdxx/xtypes"

	va "github.com/demdxx/sendmsg/internal/varaccessor"
)

type DefaultMessage struct {
	Recipients []string
	CC         []string
	BCC        []string
	Subject    string
	HTML       string
	PlainText  string
	Attaches   []Attach
	Vars       map[string]any
}

func (m *DefaultMessage) GetRecipients() []string { return m.Recipients }
func (m *DefaultMessage) GetCC() []string         { return m.CC }
func (m *DefaultMessage) GetBCC() []string        { return m.BCC }
func (m *DefaultMessage) GetAttaches() []Attach   { return m.Attaches }

// GetSubject returns the subject. The message variables have priority over the given defaults.
func (m *DefaultMessage) GetSubject(ctx context.Context, vars map[string]any) (string, error) {
	return va.ReplaceVars(m.Subject, xtypes.Map[string, any](vars).Merge(m.Vars)), nil
}

// GetHTML returns the HTML content. Values of variables are escaped, except for the template.HTML type.
func (m *DefaultMessage) GetHTML(ctx context.Context, vars map[string]any) (string, error) {
	return va.ReplaceVarsHTML(m.HTML, xtypes.Map[string, any](vars).Merge(m.Vars)), nil
}

func (m *DefaultMessage) GetPlainText(ctx context.Context, vars map[string]any) (string, error) {
	return va.ReplaceVars(m.PlainText, xtypes.Map[string, any](vars).Merge(m.Vars)), nil
}

func (m *DefaultMessage) GetVars() map[string]any { return m.Vars }

func (m *DefaultMessage) Complete() error { return nil }

var _ Message = (*DefaultMessage)(nil)
