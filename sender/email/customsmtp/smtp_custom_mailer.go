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

	if err := m.writeHeaders(body, t); err != nil {
		return nil, err
	}
	body.WriteString("Content-Type: multipart/alternative; boundary=" + writer.Boundary() + "\n\n")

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
		fmt.Fprintf(body, "%s: %s\n", header[0], header[1])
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
