package sendmsg

import (
	"context"
	"html/template"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/demdxx/sendmsg/template/godef"
)

func TestTemplateMessageVarsPriority(t *testing.T) {
	ctx := context.Background()
	const content = "{{.a}} {{.b}} {{.c}}"
	tmpl, err := godef.NewHTMLTemplate("test", content, content, godef.WithHTMLVars(map[string]any{
		"a": "template", "b": "template", "c": "template",
	}))
	require.NoError(t, err)
	msg := &TemplateMessage{Template: tmpl, Vars: map[string]any{"c": "message"}}
	defaults := map[string]any{"b": "sender", "c": "sender"}

	subject, err := msg.GetSubject(ctx, defaults)
	require.NoError(t, err)
	assert.Equal(t, "template sender message", subject)
	html, err := msg.GetHTML(ctx, defaults)
	require.NoError(t, err)
	assert.Equal(t, "template sender message", html)
}

func TestDefaultMessage(t *testing.T) {
	ctx := context.Background()
	const content = "<i>{{a}}</i> {{b}} {{c}} {{unknown}}"
	msg := &DefaultMessage{Subject: content, HTML: content, PlainText: content, Vars: map[string]any{
		"a": "<script>", "b": template.HTML("<b>ok</b>"),
	}}
	defaults := map[string]any{"a": "sender", "c": "sender"}

	const plain = "<i><script></i> <b>ok</b> sender {{unknown}}"
	subject, _ := msg.GetSubject(ctx, defaults)
	assert.Equal(t, plain, subject)
	text, _ := msg.GetPlainText(ctx, defaults)
	assert.Equal(t, plain, text)
	html, _ := msg.GetHTML(ctx, defaults)
	assert.Equal(t, "<i>&lt;script&gt;</i> <b>ok</b> sender {{unknown}}", html)
}
