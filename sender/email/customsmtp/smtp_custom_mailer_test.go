package customsmtp

import (
	"bytes"
	"encoding/base64"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	netmail "net/mail"
	"net/smtp"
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
	client.send = func(addr string, _ smtp.Auth, from string, to []string, msg []byte) error {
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

func parse(t *testing.T, msg []byte) (netmail.Header, [][]byte) {
	t.Helper()
	m, err := netmail.ReadMessage(bytes.NewReader(msg))
	require.NoError(t, err)
	_, params, err := mime.ParseMediaType(m.Header.Get("Content-Type"))
	require.NoError(t, err)
	var parts [][]byte
	// The reader decodes quoted-printable parts transparently
	for r := multipart.NewReader(m.Body, params["boundary"]); ; {
		part, err := r.NextPart()
		if errors.Is(err, io.EOF) {
			return m.Header, parts
		}
		require.NoError(t, err)
		data, err := io.ReadAll(part)
		require.NoError(t, err)
		parts = append(parts, data)
	}
}

func TestSend(t *testing.T) {
	client, sent := newTestClient(t, nil)
	tx := testTransmission()
	tx.PlainText = strings.Repeat("Длинная строка = ", 20) + "\r\nконец"
	tx.CC = []string{"cc@example.com"}
	tx.BCC = []string{"bcc@example.com"}
	tx.Headers = map[string]string{"X-Test": "value", "Bcc": "leak@example.com", "content-type": "text/plain"}
	tx.Attachments = []mail.Attachment{{Filename: "file.txt", Bytes: []byte("content")}}

	_, err := client.Send(tx)
	require.NoError(t, err)
	assert.Equal(t, "smtp.example.com:587", sent.addr)
	assert.Equal(t, "from@example.com", sent.from)
	assert.Equal(t, []string{"a@example.com", "cc@example.com", "bcc@example.com"}, sent.to)

	header, parts := parse(t, sent.msg)
	from, err := header.AddressList("From")
	require.NoError(t, err)
	assert.Equal(t, []*netmail.Address{{Name: "Почта", Address: "from@example.com"}}, from)
	assert.Equal(t, "Subject", header.Get("Subject"))
	assert.Equal(t, "a@example.com", header.Get("To"))
	assert.Equal(t, "cc@example.com", header.Get("Cc"))
	assert.Equal(t, "value", header.Get("X-Test"))
	assert.Empty(t, header.Get("Bcc"))
	assert.Len(t, header["Content-Type"], 1)

	require.Len(t, parts, 3)
	assert.Equal(t, tx.PlainText, string(parts[0]))
	assert.Equal(t, tx.HTML, string(parts[1]))
	assert.Equal(t, base64.StdEncoding.EncodeToString([]byte("content")), string(parts[2]))
}

func TestSendCustomFrom(t *testing.T) {
	client, sent := newTestClient(t, nil)
	tx := testTransmission()
	tx.Headers = map[string]string{"From": "other@example.com"}
	_, err := client.Send(tx)
	require.NoError(t, err)
	header, _ := parse(t, sent.msg)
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
