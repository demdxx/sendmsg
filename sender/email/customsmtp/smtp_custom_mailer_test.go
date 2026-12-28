package customsmtp

import (
	"bytes"
	"encoding/base64"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	netmail "net/mail"
	"net/smtp"
	"strings"
	"testing"

	"github.com/ainsleyclark/go-mail/mail"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type sentMail struct {
	calls int
	addr  string
	from  string
	to    []string
	msg   []byte
}

type parsedPart struct {
	contentType string
	filename    string
	body        string
}

func newTestClient(t *testing.T, fromName string) (*smtpClient, *sentMail) {
	t.Helper()
	mailer, err := NewSMTP(mail.Config{
		URL:         "smtp.example.com",
		Port:        587,
		FromAddress: "from@example.com",
		FromName:    fromName,
		Password:    "secret",
	})
	require.NoError(t, err)

	sent := &sentMail{}
	client := mailer.(*smtpClient)
	client.send = func(addr string, _ smtp.Auth, from string, to []string, msg []byte) error {
		sent.calls++
		sent.addr, sent.from, sent.to, sent.msg = addr, from, to, msg
		return nil
	}
	return client, sent
}

func newTransmission() *mail.Transmission {
	return &mail.Transmission{
		Recipients: []string{"to@example.com"},
		Subject:    "Hello",
		PlainText:  "plain",
		HTML:       "<b>short</b>",
	}
}

func parseMessage(t *testing.T, msg []byte) (netmail.Header, []parsedPart) {
	t.Helper()
	message, err := netmail.ReadMessage(bytes.NewReader(msg))
	require.NoError(t, err)

	mediaType, params, err := mime.ParseMediaType(message.Header.Get("Content-Type"))
	require.NoError(t, err)
	require.Equal(t, "multipart/alternative", mediaType)

	var parts []parsedPart
	reader := multipart.NewReader(message.Body, params["boundary"])
	for {
		part, err := reader.NextRawPart()
		if err == io.EOF {
			return message.Header, parts
		}
		require.NoError(t, err)

		parts = append(parts, parsedPart{
			contentType: part.Header.Get("Content-Type"),
			filename:    part.FileName(),
			body:        decodePart(t, part),
		})
	}
}

func decodePart(t *testing.T, part *multipart.Part) string {
	t.Helper()
	var reader io.Reader
	switch encoding := part.Header.Get("Content-Transfer-Encoding"); encoding {
	case "quoted-printable":
		reader = quotedprintable.NewReader(part)
	case "base64":
		reader = base64.NewDecoder(base64.StdEncoding, part)
	default:
		require.Failf(t, "unexpected transfer encoding", "%q", encoding)
	}
	data, err := io.ReadAll(reader)
	require.NoError(t, err)
	return string(data)
}

func TestSendBodies(t *testing.T) {
	long := strings.Repeat("long línea = ", 50)
	tests := []struct {
		name, plain, html string
	}{
		{"short", "plain", "<b>short</b>"},
		{"html only", "", "<b>short</b>"},
		{"long", long, "<p>" + long + "</p>"},
		{"multiline", "one\r\ntwo\r\nthree", "<p>\r\none\r\n</p>\r\n"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			client, sent := newTestClient(t, "Sender")
			tx := newTransmission()
			tx.PlainText, tx.HTML = test.plain, test.html

			_, err := client.Send(tx)
			require.NoError(t, err)

			var want []parsedPart
			if test.plain != "" {
				want = append(want, parsedPart{contentType: "text/plain", body: test.plain})
			}
			want = append(want, parsedPart{contentType: "text/html", body: test.html})
			_, parts := parseMessage(t, sent.msg)
			assert.Equal(t, want, parts)
		})
	}
}

func TestSendAttachments(t *testing.T) {
	client, sent := newTestClient(t, "Sender")
	tx := newTransmission()
	binary := string([]byte{0, 1, 2, 0xfe, 0xff, '\r', '\n'})
	tx.Attachments = []mail.Attachment{
		{Filename: "note.txt", Bytes: []byte("some note")},
		{Filename: "data.bin", Bytes: []byte(binary)},
	}

	_, err := client.Send(tx)
	require.NoError(t, err)

	_, parts := parseMessage(t, sent.msg)
	require.Len(t, parts, 4)
	assert.Equal(t, "plain", parts[0].body)
	assert.Equal(t, "<b>short</b>", parts[1].body)
	assert.Equal(t, "note.txt", parts[2].filename)
	assert.Equal(t, "some note", parts[2].body)
	assert.Equal(t, "data.bin", parts[3].filename)
	assert.Equal(t, binary, parts[3].body)
}

func TestSendHeaders(t *testing.T) {
	for _, fromName := range []string{"Sender", `Doe, "Jane"`, "Жанна"} {
		t.Run(fromName, func(t *testing.T) {
			client, sent := newTestClient(t, fromName)
			tx := newTransmission()
			tx.Recipients = []string{"a@example.com", "b@example.com"}
			tx.CC = []string{"cc@example.com"}
			tx.BCC = []string{"bcc@example.com"}
			tx.Headers = map[string]string{
				"Reply-To": "reply@example.com",
				"X-Custom": "custom value",
			}

			_, err := client.Send(tx)
			require.NoError(t, err)

			assert.Equal(t, "smtp.example.com:587", sent.addr)
			assert.Equal(t, "from@example.com", sent.from)
			assert.Equal(t, []string{"a@example.com", "b@example.com", "cc@example.com", "bcc@example.com"}, sent.to)

			header, _ := parseMessage(t, sent.msg)
			from, err := header.AddressList("From")
			require.NoError(t, err)
			assert.Equal(t, []*netmail.Address{{Name: fromName, Address: "from@example.com"}}, from)
			assert.Equal(t, "1.0", header.Get("MIME-Version"))
			assert.Equal(t, "Hello", header.Get("Subject"))
			assert.Equal(t, "a@example.com,b@example.com", header.Get("To"))
			assert.Equal(t, "cc@example.com", header.Get("Cc"))
			assert.Equal(t, "reply@example.com", header.Get("Reply-To"))
			assert.Equal(t, "custom value", header.Get("X-Custom"))
			assert.NotContains(t, string(sent.msg), "bcc@example.com")
		})
	}
}

func TestSendSkipsReservedHeaders(t *testing.T) {
	client, sent := newTestClient(t, "Sender")
	tx := newTransmission()
	tx.Headers = map[string]string{"X-Custom": "kept"}
	for _, name := range []string{
		"from", "SUBJECT", "To", "Cc", "bcc", "mime-version", "content-type", "Content-Transfer-Encoding",
	} {
		tx.Headers[name] = "overridden"
	}

	_, err := client.Send(tx)
	require.NoError(t, err)

	header, parts := parseMessage(t, sent.msg)
	assert.Equal(t, "kept", header.Get("X-Custom"))
	assert.NotContains(t, string(sent.msg), "overridden")
	assert.Len(t, parts, 2)
}

func TestSendRejectsHeaderInjection(t *testing.T) {
	fields := map[string]func(*smtpClient, *mail.Transmission, string){
		"from name":    func(c *smtpClient, _ *mail.Transmission, v string) { c.cfg.FromName = v },
		"from address": func(c *smtpClient, _ *mail.Transmission, v string) { c.cfg.FromAddress = v },
		"subject":      func(_ *smtpClient, tx *mail.Transmission, v string) { tx.Subject = v },
		"recipient":    func(_ *smtpClient, tx *mail.Transmission, v string) { tx.Recipients = []string{v} },
		"cc":           func(_ *smtpClient, tx *mail.Transmission, v string) { tx.CC = []string{v} },
		"custom value": func(_ *smtpClient, tx *mail.Transmission, v string) { tx.Headers = map[string]string{"X-A": v} },
		"custom name":  func(_ *smtpClient, tx *mail.Transmission, v string) { tx.Headers = map[string]string{v: "a"} },
		"attached file": func(_ *smtpClient, tx *mail.Transmission, v string) {
			tx.Attachments = []mail.Attachment{{Filename: v}}
		},
	}
	for name, set := range fields {
		for _, lineBreak := range []string{"\r\n", "\n", "\r"} {
			t.Run(name, func(t *testing.T) {
				client, sent := newTestClient(t, "Sender")
				tx := newTransmission()
				set(client, tx, "a"+lineBreak+"X-Injected: yes")

				_, err := client.Send(tx)
				require.ErrorIs(t, err, errInvalidHeader)
				assert.Zero(t, sent.calls)
			})
		}
	}
}

func TestSendRejectsInvalidHeaderNames(t *testing.T) {
	for _, name := range []string{"", "X A", "X:A", "X-Ж", "X\tA"} {
		t.Run(name, func(t *testing.T) {
			client, sent := newTestClient(t, "Sender")
			tx := newTransmission()
			tx.Headers = map[string]string{name: "value"}

			_, err := client.Send(tx)
			require.ErrorIs(t, err, errInvalidHeader)
			assert.Zero(t, sent.calls)
		})
	}
}

func TestSendKeepsCallerSlices(t *testing.T) {
	client, sent := newTestClient(t, "Sender")
	backing := []string{"to@example.com", "keep1", "keep2"}
	tx := newTransmission()
	tx.Recipients = backing[:1]
	tx.CC = []string{"cc@example.com"}
	tx.BCC = []string{"bcc@example.com"}

	_, err := client.Send(tx)
	require.NoError(t, err)
	assert.Equal(t, []string{"to@example.com", "cc@example.com", "bcc@example.com"}, sent.to)
	assert.Equal(t, []string{"to@example.com", "keep1", "keep2"}, backing)
}

func TestSendReturnsSendError(t *testing.T) {
	client, _ := newTestClient(t, "Sender")
	errSend := errors.New("send failed")
	client.send = func(string, smtp.Auth, string, []string, []byte) error { return errSend }

	_, err := client.Send(newTransmission())
	assert.ErrorIs(t, err, errSend)
}

// failOnWriter fails once the data contains the marker.
type failOnWriter struct {
	marker string
	err    error
}

func (w *failOnWriter) Write(p []byte) (int, error) {
	if bytes.Contains(p, []byte(w.marker)) {
		return 0, w.err
	}
	return len(p), nil
}

func TestWriteQuotedPartReturnsErrors(t *testing.T) {
	errWrite := errors.New("write failed")
	tests := map[string]struct{ marker, content string }{
		"create": {"Content-Type", "body"},
		"write":  {"body", strings.Repeat("body", 100)},
		"close":  {"body", "body"}, // short content is flushed only by Close
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			writer := multipart.NewWriter(&failOnWriter{marker: test.marker, err: errWrite})
			assert.ErrorIs(t, writeQuotedPart(writer, "text/plain", test.content), errWrite)
		})
	}
}
