# Message sender abstraction

`sendmsg` is a small Go library which provides a single interface for sending
messages through different channels. Messages can be built from raw content or
from templates and delivered by one or several registered senders.

- Email delivery via SMTP, Mailgun, SendGrid, SparkPost, Postal and Postmark
- HTML and text templates with default variables and pre-render hooks
- Recipients, CC, BCC, default headers and attachments
- Custom senders via the `sendmsg.Sender` interface

## Installation

Requires Go 1.24 or newer.

```sh
go get github.com/demdxx/sendmsg
```

## Usage

```go
package main

import (
  "context"
  "log"

  "github.com/demdxx/sendmsg"
  "github.com/demdxx/sendmsg/sender/email"
  "github.com/demdxx/sendmsg/template"
  "github.com/demdxx/sendmsg/template/godef"
)

func main() {
  ctx := context.Background()

  emailSender, err := email.New(
    email.WithConfig("smtp", &email.Config{
      URL:         "smtp.gmail.com",
      Port:        587,
      FromAddress: "hello@mail.com",
      FromName:    "Mailer",
      Password:    "password",
    }),
    // Default vars for all messages
    email.WithVars(map[string]any{
      "company": "My Awesome Company",
    }),
  )
  if err != nil {
    log.Fatal(err)
  }

  registerTmpl, err := godef.NewHTMLTemplate(
    "register",
    "Welcome to {{.company}}",
    "<p>Hello, {{.name}}!</p>",
  )
  if err != nil {
    log.Fatal(err)
  }

  messanger := sendmsg.NewDefaultMessanger(template.NewDefaultStorage(registerTmpl)).
    RegisterSender("email", emailSender)

  err = messanger.Send(ctx,
    sendmsg.WithTemplate("register"),
    sendmsg.WithSender("email"),
    sendmsg.WithRecipients([]string{"smith@mail.com"}, nil, nil),
    sendmsg.WithVars(map[string]any{
      "name": "Mr. Smith",
    }),
  )
  if err != nil {
    log.Fatal(err)
  }
}
```

A message can also be sent without a template. In this case the subject and both
HTML and text contents are required:

```go
err = messanger.Send(ctx,
  sendmsg.WithRecipients([]string{"smith@mail.com"}, nil, nil),
  sendmsg.WithSubject("Your report"),
  sendmsg.WithContent("<p>See the attachment</p>", "See the attachment"),
  sendmsg.WithAttaches(attach.NewRaw("report.txt", "text/plain", []byte("..."))),
)
```

Use `attach.NewIO` to read an attachment from an `io.Reader`.

### Variables

Variables with the same name are applied in the following order, the last one wins:

1. defaults of the template: `godef.WithHTMLVars`, `godef.WithTextVars`
2. defaults of the sender: `email.WithVars`
3. variables of the message: `sendmsg.WithVars`

Values are escaped in HTML content. Use the `template.HTML` type from
`html/template` to insert trusted markup.

### Several senders

Without `sendmsg.WithSender` the message is sent by all registered senders in the
order of their names. An error of one sender doesn't stop the others: `Send`
returns all errors joined, use `errors.Is` and `errors.As` to check them.

The context deadline and cancellation are supported by the `smtp` and `mailgun`
drivers and by custom mailers which implement `email.ContextMailer`. For other
drivers the context is checked only before sending.

## Email drivers

The driver name is the first argument of `email.WithConfig`; an empty name means
`smtp`. `FromAddress` and `FromName` are required for all drivers.

| Driver      | Other config fields                                 | Implementation |
|-------------|-----------------------------------------------------|----------------|
| `smtp`      | `URL` (host), `Port`, `Password`                    | built-in |
| `mailgun`   | `APIKey`, `Domain`, `URL` (optional)                | [mailgun-go/v4](https://github.com/mailgun/mailgun-go) |
| `sendgrid`  | `APIKey`                                            | [go-mail](https://github.com/ainsleyclark/go-mail) |
| `sparkpost` | `APIKey`, `URL`                                     | [go-mail](https://github.com/ainsleyclark/go-mail) |
| `postal`    | `APIKey`, `URL`                                     | [go-mail](https://github.com/ainsleyclark/go-mail) |
| `postmark`  | `APIKey`                                            | [go-mail](https://github.com/ainsleyclark/go-mail) |

All email drivers require HTML content, so use HTML templates for emails.

Any other provider can be connected with `email.WithMailer`, which accepts an
implementation of the `email.Mailer` interface.

### Mailgun

```go
emailSender, err := email.New(
  email.WithConfig("mailgun", &email.Config{
    Domain:      "mg.example.com",
    APIKey:      "api-key",
    FromAddress: "hello@example.com",
    FromName:    "Mailer",
    // Optional, the US region is used by default
    URL: "https://api.eu.mailgun.net",
  }),
)
```

The API version in `URL` can be omitted, `/v3` is used by default. Set `Client`
to use a custom `*http.Client`; the default one has a 10 second timeout.

## TODO

- [ ] Add Telegram sender implementation
- [ ] Add Slack sender implementation
- [ ] Add WhatsApp sender implementation
- [ ] Add Viber sender implementation
- [ ] Add Facebook sender implementation
- [ ] Add Equipos sender implementation
- [ ] Add Line sender implementation
- [ ] Add WeChat sender implementation
- [ ] Add Skype sender implementation
- [ ] Add Signal sender implementation
- [ ] Add Discord sender implementation
- [ ] Add Snapchat sender implementation
- [ ] Add SMS sender implementation
- [X] Add EMail sender implementation
