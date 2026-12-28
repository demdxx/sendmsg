package mailgun

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ainsleyclark/go-mail/mail"
	"github.com/stretchr/testify/assert"
)

func testConfig(url string) mail.Config {
	return mail.Config{
		URL:         url,
		APIKey:      "key",
		Domain:      "example.com",
		FromAddress: "from@example.com",
		FromName:    "Mailer",
	}
}

func TestNewValidation(t *testing.T) {
	for name, reset := range map[string]func(*mail.Config){
		"domain":       func(c *mail.Config) { c.Domain = "" },
		"api key":      func(c *mail.Config) { c.APIKey = "" },
		"from address": func(c *mail.Config) { c.FromAddress = "" },
		"from name":    func(c *mail.Config) { c.FromName = "" },
	} {
		t.Run(name, func(t *testing.T) {
			cfg := testConfig("")
			reset(&cfg)
			_, err := New(cfg)
			assert.ErrorContains(t, err, name)
		})
	}
}

func TestAPIBase(t *testing.T) {
	assert.Equal(t, "https://api.mailgun.net/v3", apiBase(""))
	assert.Equal(t, "https://api.eu.mailgun.net/v3", apiBase("https://api.eu.mailgun.net"))
	assert.Equal(t, "https://api.eu.mailgun.net/v3", apiBase("https://api.eu.mailgun.net/"))
	assert.Equal(t, "https://api.eu.mailgun.net/v3", apiBase("https://api.eu.mailgun.net/v3/"))
}

func TestSend(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v3/example.com/messages", r.URL.Path)
		user, password, _ := r.BasicAuth()
		assert.Equal(t, "api", user)
		assert.Equal(t, "key", password)

		if !assert.NoError(t, r.ParseMultipartForm(1<<20)) {
			return
		}
		form := r.MultipartForm
		assert.Equal(t, []string{"Mailer <from@example.com>"}, form.Value["from"])
		assert.Equal(t, []string{"a@example.com", "b@example.com"}, form.Value["to"])
		assert.Equal(t, []string{"cc@example.com"}, form.Value["cc"])
		assert.Equal(t, []string{"bcc@example.com"}, form.Value["bcc"])
		assert.Equal(t, []string{"Subject"}, form.Value["subject"])
		assert.Equal(t, []string{"<b>Hi</b>"}, form.Value["html"])
		assert.Equal(t, []string{"Hi"}, form.Value["text"])
		assert.Equal(t, []string{"value"}, form.Value["h:X-Test"])
		if files := form.File["attachment"]; assert.Len(t, files, 1) {
			assert.Equal(t, "file.txt", files[0].Filename)
			f, err := files[0].Open()
			if assert.NoError(t, err) {
				data, _ := io.ReadAll(f)
				assert.Equal(t, "content", string(data))
			}
		}
		_, _ = w.Write([]byte(`{"id":"<1@example.com>","message":"Queued. Thank you."}`))
	}))
	defer srv.Close()

	mailer, err := New(testConfig(srv.URL))
	if !assert.NoError(t, err) {
		return
	}
	resp, err := mailer.Send(&mail.Transmission{
		Recipients:  []string{"a@example.com", "b@example.com"},
		CC:          []string{"cc@example.com"},
		BCC:         []string{"bcc@example.com"},
		Subject:     "Subject",
		HTML:        "<b>Hi</b>",
		PlainText:   "Hi",
		Headers:     map[string]string{"X-Test": "value"},
		Attachments: []mail.Attachment{{Filename: "file.txt", Bytes: []byte("content")}},
	})
	assert.NoError(t, err)
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, "<1@example.com>", resp.ID)
	assert.Equal(t, "Queued. Thank you.", resp.Message)
}

func TestSendError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte("Forbidden"))
	}))
	defer srv.Close()

	mailer, err := New(testConfig(srv.URL))
	if !assert.NoError(t, err) {
		return
	}

	_, err = mailer.Send(&mail.Transmission{})
	assert.ErrorContains(t, err, "requires recipients")

	resp, err := mailer.Send(&mail.Transmission{
		Recipients: []string{"a@example.com"}, Subject: "Subject", HTML: "Hi",
	})
	assert.ErrorContains(t, err, "Forbidden")
	assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
	assert.Equal(t, "Forbidden", string(resp.Body))
}
