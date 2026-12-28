// Package mailgun provides the email driver based on the official Mailgun SDK.
package mailgun

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/ainsleyclark/go-mail/mail"
	mailgunsdk "github.com/mailgun/mailgun-go/v4"
)

// defaultTimeout of the HTTP client if a custom one is not defined in the config
const defaultTimeout = 10 * time.Second

// versionSuffix matches the API version at the end of the base URL
var versionSuffix = regexp.MustCompile(`/v[1-5]$`)

type mailgunClient struct {
	from   string
	client *mailgunsdk.MailgunImpl
}

// New creates a new Mailgun client. Configuration is validated before initialisation.
//
// Config.URL is optional, the US region is used by default. For the EU region
// use "https://api.eu.mailgun.net". The API version suffix can be omitted.
func New(cfg mail.Config) (mail.Mailer, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if cfg.Domain == "" {
		return nil, errors.New("driver requires a domain")
	}
	client := mailgunsdk.NewMailgun(cfg.Domain, cfg.APIKey)
	client.SetAPIBase(apiBase(cfg.URL))
	if cfg.Client != nil {
		client.SetClient(cfg.Client)
	} else {
		client.SetClient(&http.Client{Timeout: defaultTimeout})
	}
	return &mailgunClient{
		from:   fmt.Sprintf("%s <%s>", cfg.FromName, cfg.FromAddress),
		client: client,
	}, nil
}

// Send mail via the Mailgun API
func (m *mailgunClient) Send(t *mail.Transmission) (mail.Response, error) {
	return m.SendContext(context.Background(), t)
}

// SendContext sends mail via the Mailgun API with the context
func (m *mailgunClient) SendContext(ctx context.Context, t *mail.Transmission) (mail.Response, error) {
	if err := t.Validate(); err != nil {
		return mail.Response{}, err
	}

	msg := mailgunsdk.NewMessage(m.from, t.Subject, t.PlainText, t.Recipients...)
	msg.SetHTML(t.HTML)
	for _, cc := range t.CC {
		msg.AddCC(cc)
	}
	for _, bcc := range t.BCC {
		msg.AddBCC(bcc)
	}
	for _, attachment := range t.Attachments {
		msg.AddBufferAttachment(attachment.Filename, attachment.Bytes)
	}
	for key, value := range t.Headers {
		msg.AddHeader(key, value)
	}

	message, id, err := m.client.Send(ctx, msg)
	if err != nil {
		var respErr *mailgunsdk.UnexpectedResponseError
		if errors.As(err, &respErr) {
			return mail.Response{StatusCode: respErr.Actual, Body: respErr.Data}, err
		}
		return mail.Response{}, err
	}
	return mail.Response{
		StatusCode: http.StatusOK,
		ID:         id,
		Message:    message,
	}, nil
}

// apiBase returns the base URL with the API version, which is required by the SDK
func apiBase(url string) string {
	url = strings.TrimRight(url, "/")
	if url == "" {
		return mailgunsdk.APIBase
	}
	if !versionSuffix.MatchString(url) {
		url += "/v3"
	}
	return url
}
