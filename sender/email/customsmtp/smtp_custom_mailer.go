package customsmtp

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"mime/quotedprintable"
	"net/http"
	netmail "net/mail"
	"net/smtp"
	"net/textproto"
	"sort"
	"strconv"
	"strings"

	"github.com/ainsleyclark/go-mail/mail"
)

// errInvalidHeader is returned when a header name or value is unsafe to send
var errInvalidHeader = errors.New("invalid mail header")

type smtpClient struct {
	cfg  mail.Config
	send smtpSendFunc
}

// smtpSendFunc defines the function for ending
// SMTP mail.Transmissions.
type smtpSendFunc func(addr string, a smtp.Auth, from string, to []string, msg []byte) error

// NewSMTP creates a new smtp client. Configuration
// is validated before initialisation.
func NewSMTP(cfg mail.Config) (mail.Mailer, error) {
	if cfg.URL == "" {
		return nil, errors.New("driver requires a url")
	}
	if cfg.FromAddress == "" {
		return nil, errors.New("driver requires from address")
	}
	if cfg.FromName == "" {
		return nil, errors.New("driver requires from name")
	}
	if cfg.Password == "" {
		return nil, errors.New("driver requires a password")
	}
	return &smtpClient{
		cfg:  cfg,
		send: smtp.SendMail,
	}, nil
}

// Send mail via plain SMTP. mail.Transmissions are validated
// before sending and attachments are added. Returns
// an error upon failure.
func (m *smtpClient) Send(t *mail.Transmission) (mail.Response, error) {
	err := t.Validate()
	if err != nil {
		return mail.Response{}, err
	}

	auth := smtp.PlainAuth("", m.cfg.FromAddress, m.cfg.Password, m.cfg.URL)
	mailData, err := m.bytes(t)
	if err != nil {
		return mail.Response{}, err
	}
	err = m.send(m.cfg.URL+":"+strconv.Itoa(m.cfg.Port), auth, m.cfg.FromAddress, m.getTo(t), mailData)
	if err != nil {
		return mail.Response{}, err
	}

	return mail.Response{
		StatusCode: http.StatusOK,
		Message:    "Email sent successfully",
	}, nil
}

// getTo returns the envelope recipients (To, CC and BCC) in a new slice,
// the slices of the transmission are never modified.
func (m *smtpClient) getTo(t *mail.Transmission) []string {
	to := make([]string, 0, len(t.Recipients)+len(t.CC)+len(t.BCC))
	to = append(to, t.Recipients...)
	to = append(to, t.CC...)
	to = append(to, t.BCC...)
	return to
}

func (m *smtpClient) bytes(t *mail.Transmission) ([]byte, error) {
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)

	if err := m.writeHeaders(body, t, writer.Boundary()); err != nil {
		return nil, err
	}

	if t.PlainText != "" {
		if err := writeQuotedPart(writer, "text/plain", t.PlainText); err != nil {
			return nil, err
		}
	}

	if t.HTML != "" {
		if err := writeQuotedPart(writer, "text/html", t.HTML); err != nil {
			return nil, err
		}
	}

	for _, attachment := range t.Attachments {
		if err := validateHeaderValue("attachment filename", attachment.Filename); err != nil {
			return nil, err
		}
		part, err := writer.CreatePart(textproto.MIMEHeader{
			"Content-Type":              {attachment.Mime()},
			"Content-Transfer-Encoding": {"base64"},
			"Content-Disposition":       {"attachment; filename=" + attachment.Filename},
		})
		if err != nil {
			return nil, err
		}
		if _, err = io.WriteString(part, attachment.B64()); err != nil {
			return nil, err
		}
	}

	if err := writer.Close(); err != nil {
		return nil, err
	}

	return body.Bytes(), nil
}

// writeHeaders writes the message header block including the empty line
// which separates it from the body.
func (m *smtpClient) writeHeaders(body *bytes.Buffer, t *mail.Transmission, boundary string) error {
	// Validate the raw values, before the address formatting can encode them
	if err := validateHeaderValue("From", m.cfg.FromName+m.cfg.FromAddress); err != nil {
		return err
	}
	from := netmail.Address{Name: m.cfg.FromName, Address: m.cfg.FromAddress}

	headers := [][2]string{
		{"MIME-Version", "1.0"},
		{"From", from.String()},
		{"Subject", t.Subject},
		{"To", strings.Join(t.Recipients, ",")},
	}
	if t.HasCC() {
		headers = append(headers, [2]string{"CC", strings.Join(t.CC, ",")})
	}

	// Sort custom headers to keep the output deterministic
	names := make([]string, 0, len(t.Headers))
	for name := range t.Headers {
		if !isReservedHeader(name) {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		if err := validateHeaderName(name); err != nil {
			return err
		}
		headers = append(headers, [2]string{name, t.Headers[name]})
	}

	headers = append(headers, [2]string{"Content-Type", "multipart/alternative; boundary=" + boundary})

	for _, header := range headers {
		if err := validateHeaderValue(header[0], header[1]); err != nil {
			return err
		}
		_, _ = fmt.Fprintf(body, "%s: %s\n", header[0], header[1])
	}
	body.WriteString("\n")
	return nil
}

// isReservedHeader reports whether the header is controlled by the mailer
// itself. Custom values are skipped, as they would duplicate the generated
// header, break the MIME structure or disclose the BCC list.
func isReservedHeader(name string) bool {
	switch strings.ToLower(name) {
	case "mime-version", "from", "subject", "to", "cc", "bcc",
		"content-type", "content-transfer-encoding":
		return true
	}
	return false
}

// validateHeaderName accepts only the characters allowed in a field name:
// printable US-ASCII except space and colon (RFC 5322, section 3.6.8).
func validateHeaderName(name string) error {
	if name == "" {
		return fmt.Errorf("%w: empty name", errInvalidHeader)
	}
	for i := 0; i < len(name); i++ {
		if c := name[i]; c <= ' ' || c > '~' || c == ':' {
			return fmt.Errorf("%w: invalid name %q", errInvalidHeader, name)
		}
	}
	return nil
}

// validateHeaderValue rejects line breaks, which allow to inject
// additional headers or message content.
func validateHeaderValue(name, value string) error {
	if strings.ContainsAny(value, "\r\n") {
		return fmt.Errorf("%w: %s must not contain CR or LF", errInvalidHeader, name)
	}
	return nil
}

// writeQuotedPart writes content as a complete quoted-printable part.
func writeQuotedPart(writer *multipart.Writer, contentType, content string) error {
	part, err := writer.CreatePart(textproto.MIMEHeader{
		"Content-Type":              {contentType},
		"Content-Transfer-Encoding": {"quoted-printable"},
	})
	if err != nil {
		return err
	}
	quoted := quotedprintable.NewWriter(part)
	if _, err = io.WriteString(quoted, content); err != nil {
		return err
	}
	// The last line stays buffered until Close, which must happen
	// before the next part is created
	return quoted.Close()
}
