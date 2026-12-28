package customsmtp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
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

// base64LineLen is the max length of an encoded line (RFC 2045)
const base64LineLen = 76

type smtpClient struct {
	cfg  mail.Config
	send smtpSendFunc
}

// smtpSendFunc defines the function for ending
// SMTP mail.Transmissions.
type smtpSendFunc func(ctx context.Context, addr string, a smtp.Auth, from string, to []string, msg []byte) error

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
		send: sendMail,
	}, nil
}

// Send mail via plain SMTP. mail.Transmissions are validated
// before sending and attachments are added. Returns
// an error upon failure.
func (m *smtpClient) Send(t *mail.Transmission) (mail.Response, error) {
	return m.SendContext(context.Background(), t)
}

// SendContext is the same as Send, but sending can be interrupted by the context.
// Without a deadline in the context the default timeout is used.
func (m *smtpClient) SendContext(ctx context.Context, t *mail.Transmission) (mail.Response, error) {
	err := t.Validate()
	if err != nil {
		return mail.Response{}, err
	}

	auth := smtp.PlainAuth("", m.cfg.FromAddress, m.cfg.Password, m.cfg.URL)
	mailData, err := m.bytes(t)
	if err != nil {
		return mail.Response{}, err
	}
	err = m.send(ctx, m.cfg.URL+":"+strconv.Itoa(m.cfg.Port), auth, m.cfg.FromAddress, m.getTo(t), mailData)
	if err != nil {
		return mail.Response{}, err
	}

	return mail.Response{
		StatusCode: http.StatusOK,
		Message:    "Email sent successfully",
	}, nil
}

func (m *smtpClient) getTo(t *mail.Transmission) []string {
	to := make([]string, 0, len(t.Recipients)+len(t.CC)+len(t.BCC))
	to = append(to, t.Recipients...)
	to = append(to, t.CC...)
	to = append(to, t.BCC...)
	return to
}

// bytes builds the message. The content is multipart/alternative, which is
// nested into multipart/mixed if there are attachments.
func (m *smtpClient) bytes(t *mail.Transmission) ([]byte, error) {
	body := &bytes.Buffer{}
	if err := m.writeHeaders(body, t); err != nil {
		return nil, err
	}

	content, contentType, err := alternativeContent(t)
	if err != nil {
		return nil, err
	}
	if !t.HasAttachments() {
		fmt.Fprintf(body, "Content-Type: %s\n\n", contentType)
		body.Write(content)
		return body.Bytes(), nil
	}

	writer := multipart.NewWriter(body)
	fmt.Fprintf(body, "Content-Type: multipart/mixed; boundary=%s\n\n", writer.Boundary())
	part, err := writer.CreatePart(textproto.MIMEHeader{"Content-Type": {contentType}})
	if err != nil {
		return nil, err
	}
	if _, err = part.Write(content); err != nil {
		return nil, err
	}
	for _, attachment := range t.Attachments {
		if err = writeAttachment(writer, attachment); err != nil {
			return nil, err
		}
	}
	if err = writer.Close(); err != nil {
		return nil, err
	}
	return body.Bytes(), nil
}

// alternativeContent returns the text and HTML versions of the message with the content type
func alternativeContent(t *mail.Transmission) ([]byte, string, error) {
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	if t.PlainText != "" {
		if err := writeQuotedPart(writer, "text/plain; charset=utf-8", t.PlainText); err != nil {
			return nil, "", err
		}
	}
	if t.HTML != "" {
		if err := writeQuotedPart(writer, "text/html; charset=utf-8", t.HTML); err != nil {
			return nil, "", err
		}
	}
	if err := writer.Close(); err != nil {
		return nil, "", err
	}
	return body.Bytes(), "multipart/alternative; boundary=" + writer.Boundary(), nil
}

func writeAttachment(writer *multipart.Writer, attachment mail.Attachment) error {
	part, err := writer.CreatePart(textproto.MIMEHeader{
		"Content-Type":              {attachment.Mime()},
		"Content-Transfer-Encoding": {"base64"},
		// FormatMediaType quotes and encodes the file name if necessary
		"Content-Disposition": {mime.FormatMediaType("attachment", map[string]string{
			"filename": attachment.Filename,
		})},
	})
	if err != nil {
		return err
	}
	for data := attachment.B64(); data != ""; {
		n := min(len(data), base64LineLen)
		if _, err = io.WriteString(part, data[:n]+"\r\n"); err != nil {
			return err
		}
		data = data[n:]
	}
	return nil
}

// encodeSubject encodes a non-ASCII subject (RFC 2047) and folds it into short lines
func encodeSubject(subject string) string {
	encoded := mime.BEncoding.Encode("utf-8", subject)
	if encoded == subject {
		return subject
	}
	return strings.ReplaceAll(encoded, "?= =?", "?=\n =?")
}

// writeHeaders writes the message headers, except for the Content-Type.
// Custom headers can override From, other headers controlled by the driver are skipped.
func (m *smtpClient) writeHeaders(body *bytes.Buffer, t *mail.Transmission) error {
	from := netmail.Address{Name: m.cfg.FromName, Address: m.cfg.FromAddress}
	headers := [][2]string{
		{"MIME-Version", "1.0"},
		{"Subject", t.Subject},
		{"To", strings.Join(t.Recipients, ",")},
	}
	if t.HasCC() {
		headers = append(headers, [2]string{"CC", strings.Join(t.CC, ",")})
	}

	names := make([]string, 0, len(t.Headers))
	for name := range t.Headers {
		names = append(names, name)
	}
	sort.Strings(names)

	customFrom := false
	for _, name := range names {
		switch strings.ToLower(name) {
		case "mime-version", "subject", "to", "cc", "bcc", "content-type", "content-transfer-encoding":
			continue
		case "from":
			if customFrom {
				continue
			}
			customFrom = true
		}
		headers = append(headers, [2]string{name, t.Headers[name]})
	}
	if !customFrom {
		headers = append(headers, [2]string{"From", from.String()})
	}

	for _, header := range headers {
		if !isHeaderName(header[0]) {
			return fmt.Errorf("invalid header name %q", header[0])
		}
		if strings.ContainsAny(header[1], "\r\n") {
			return fmt.Errorf("header %q contains a line break", header[0])
		}
		value := header[1]
		if header[0] == "Subject" {
			value = encodeSubject(value)
		}
		fmt.Fprintf(body, "%s: %s\n", header[0], value)
	}
	return nil
}

// isHeaderName checks that the name has only printable ASCII chars except the colon (RFC 5322)
func isHeaderName(name string) bool {
	for i := 0; i < len(name); i++ {
		if name[i] <= ' ' || name[i] > '~' || name[i] == ':' {
			return false
		}
	}
	return name != ""
}

func writeQuotedPart(writer *multipart.Writer, contentType, content string) error {
	part, err := writer.CreatePart(textproto.MIMEHeader{
		"Content-Type":              {contentType},
		"Content-Transfer-Encoding": {"quoted-printable"},
	})
	if err != nil {
		return err
	}
	qp := quotedprintable.NewWriter(part)
	if _, err = io.WriteString(qp, content); err != nil {
		return err
	}
	// Close flushes the last line of the content
	return qp.Close()
}
