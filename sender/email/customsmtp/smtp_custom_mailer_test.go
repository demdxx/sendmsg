package customsmtp

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	netmail "net/mail"
	"net/smtp"
	"net/textproto"
	"strings"
	"testing"

	"github.com/ainsleyclark/go-mail/mail"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type sentMail struct {
	addr, from string
	to         []string
	msg        []byte
}

func newTestClient(t *testing.T, sendErr error) (*smtpClient, *sentMail) {
	t.Helper()
	mailer, err := NewSMTP(mail.Config{
		URL: "smtp.example.com", Port: 587, Password: "password",
		FromAddress: "from@example.com", FromName: "Почта",
	})
	require.NoError(t, err)
	client, sent := mailer.(*smtpClient), &sentMail{}
	client.send = func(_ context.Context, addr string, _ smtp.Auth, from string, to []string, msg []byte) error {
		*sent = sentMail{addr: addr, from: from, to: to, msg: msg}
		return sendErr
	}
	return client, sent
}

func testTransmission() *mail.Transmission {
	return &mail.Transmission{
		Recipients: []string{"a@example.com"},
		Subject:    "Subject",
		HTML:       "<b>short</b>",
	}
}

type testPart struct {
	header textproto.MIMEHeader
	data   []byte
}

func parseMultipart(t *testing.T, contentType, expected string, body io.Reader) []testPart {
	t.Helper()
	mediaType, params, err := mime.ParseMediaType(contentType)
	require.NoError(t, err)
	require.Equal(t, expected, mediaType)
	var parts []testPart
	// The reader decodes quoted-printable parts transparently
	for r := multipart.NewReader(body, params["boundary"]); ; {
		part, err := r.NextPart()
		if errors.Is(err, io.EOF) {
			return parts
		}
		require.NoError(t, err)
		data, err := io.ReadAll(part)
		require.NoError(t, err)
		parts = append(parts, testPart{header: part.Header, data: data})
	}
}

func parse(t *testing.T, msg []byte, expected string) (netmail.Header, []testPart) {
	t.Helper()
	for _, line := range strings.Split(string(msg), "\n") {
		assert.LessOrEqual(t, len(strings.TrimSuffix(line, "\r")), 998, "RFC 5322 line limit")
	}
	m, err := netmail.ReadMessage(bytes.NewReader(msg))
	require.NoError(t, err)
	return m.Header, parseMultipart(t, m.Header.Get("Content-Type"), expected, m.Body)
}

func TestSend(t *testing.T) {
	client, sent := newTestClient(t, nil)
	tx := testTransmission()
	tx.PlainText = strings.Repeat("Длинная строка = ", 20) + "\r\nконец"
	tx.CC = []string{"cc@example.com"}
	tx.BCC = []string{"bcc@example.com"}
	tx.Headers = map[string]string{"X-Test": "value", "Bcc": "leak@example.com", "content-type": "text/plain"}
	tx.Subject = strings.Repeat("Тема письма ", 100)
	content := bytes.Repeat([]byte("content"), 1000)
	tx.Attachments = []mail.Attachment{
		{Filename: "отчёт за год.txt", Bytes: content},
		{Filename: "a \"b\".txt", Bytes: []byte("x")},
	}

	_, err := client.Send(tx)
	require.NoError(t, err)
	assert.Equal(t, "smtp.example.com:587", sent.addr)
	assert.Equal(t, "from@example.com", sent.from)
	assert.Equal(t, []string{"a@example.com", "cc@example.com", "bcc@example.com"}, sent.to)

	header, parts := parse(t, sent.msg, "multipart/mixed")
	from, err := header.AddressList("From")
	require.NoError(t, err)
	assert.Equal(t, []*netmail.Address{{Name: "Почта", Address: "from@example.com"}}, from)
	subject, err := new(mime.WordDecoder).DecodeHeader(header.Get("Subject"))
	require.NoError(t, err)
	assert.Equal(t, tx.Subject, subject)
	assert.Equal(t, "a@example.com", header.Get("To"))
	assert.Equal(t, "cc@example.com", header.Get("Cc"))
	assert.Equal(t, "value", header.Get("X-Test"))
	assert.Empty(t, header.Get("Bcc"))
	assert.Len(t, header["Content-Type"], 1)

	require.Len(t, parts, 3)
	texts := parseMultipart(t, parts[0].header.Get("Content-Type"), "multipart/alternative", bytes.NewReader(parts[0].data))
	require.Len(t, texts, 2)
	assert.Equal(t, "text/plain; charset=utf-8", texts[0].header.Get("Content-Type"))
	assert.Equal(t, tx.PlainText, string(texts[0].data))
	assert.Equal(t, "text/html; charset=utf-8", texts[1].header.Get("Content-Type"))
	assert.Equal(t, tx.HTML, string(texts[1].data))

	for i, attachment := range tx.Attachments {
		part := parts[i+1]
		disposition, params, err := mime.ParseMediaType(part.header.Get("Content-Disposition"))
		require.NoError(t, err)
		assert.Equal(t, "attachment", disposition)
		assert.Equal(t, attachment.Filename, params["filename"])
		data, err := base64.StdEncoding.DecodeString(string(part.data))
		require.NoError(t, err)
		assert.Equal(t, attachment.Bytes, data)
	}
}

func TestSendCustomFrom(t *testing.T) {
	client, sent := newTestClient(t, nil)
	tx := testTransmission()
	tx.Headers = map[string]string{"From": "other@example.com"}
	_, err := client.Send(tx)
	require.NoError(t, err)
	header, parts := parse(t, sent.msg, "multipart/alternative")
	require.Len(t, parts, 1)
	assert.Equal(t, tx.HTML, string(parts[0].data))
	assert.Equal(t, "Subject", header.Get("Subject"))
	assert.Equal(t, []string{"other@example.com"}, header["From"])
}

func TestSendInvalidHeaders(t *testing.T) {
	for name, change := range map[string]func(*mail.Transmission){
		"subject":      func(tx *mail.Transmission) { tx.Subject = "a\nBcc: x@example.com" },
		"recipient":    func(tx *mail.Transmission) { tx.Recipients = []string{"a@example.com\r\nX: y"} },
		"cc":           func(tx *mail.Transmission) { tx.CC = []string{"a@example.com\nX: y"} },
		"custom value": func(tx *mail.Transmission) { tx.Headers = map[string]string{"X-A": "a\rb"} },
		"custom name":  func(tx *mail.Transmission) { tx.Headers = map[string]string{"X-A: b\nX-B": "a"} },
		"empty name":   func(tx *mail.Transmission) { tx.Headers = map[string]string{"": "a"} },
	} {
		t.Run(name, func(t *testing.T) {
			client, sent := newTestClient(t, nil)
			tx := testTransmission()
			change(tx)
			_, err := client.Send(tx)
			assert.Error(t, err)
			assert.Nil(t, sent.msg)
		})
	}
}

func TestSendError(t *testing.T) {
	errSend := errors.New("send failed")
	client, _ := newTestClient(t, errSend)
	_, err := client.Send(testTransmission())
	assert.ErrorIs(t, err, errSend)
}

func TestGetToDoesNotModifyRecipients(t *testing.T) {
	client, _ := newTestClient(t, nil)
	backing := []string{"a@example.com", "untouched"}
	tx := testTransmission()
	tx.Recipients = backing[:1]
	tx.CC = []string{"cc@example.com"}
	assert.Equal(t, []string{"a@example.com", "cc@example.com"}, client.getTo(tx))
	assert.Equal(t, "untouched", backing[1])
}
