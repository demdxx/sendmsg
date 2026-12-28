package customsmtp

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"net/smtp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// startServer runs a server for one connection, which hangs on the given command.
// The returned channel receives all lines from the client after the connection is closed.
func startServer(t *testing.T, ext, hangOn string) (string, <-chan []string) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })
	result := make(chan []string, 1)
	go func() {
		var lines []string
		defer func() { result <- lines }()
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		reply := func(s string) { _, _ = fmt.Fprint(conn, s+"\r\n") }
		reply("220 test")
		inData := false
		for scanner := bufio.NewScanner(conn); scanner.Scan(); {
			line := scanner.Text()
			lines = append(lines, line)
			cmd, _, _ := strings.Cut(line, " ")
			switch {
			case inData && line != ".":
			case inData:
				inData = false
				reply("250 accepted")
			case cmd == hangOn:
			case cmd == "EHLO":
				reply("250-test\r\n250 " + ext)
			case cmd == "AUTH":
				reply("235 ok")
			case cmd == "DATA":
				inData = true
				reply("354 go")
			case cmd == "QUIT":
				return // without a reply
			default:
				reply("250 ok")
			}
		}
	}()
	return listener.Addr().String(), result
}

func testAuth() smtp.Auth { return smtp.PlainAuth("", "user", "password", "127.0.0.1") }

func TestSendMail(t *testing.T) {
	addr, result := startServer(t, "AUTH PLAIN", "")
	err := sendMail(context.Background(), addr, testAuth(), "from@example.com",
		[]string{"a@example.com", "b@example.com"}, []byte("Subject: S\n\nbody"))
	require.NoError(t, err)
	lines := strings.Join(<-result, "\n")
	assert.Contains(t, lines, "MAIL FROM:<from@example.com>")
	assert.Contains(t, lines, "RCPT TO:<a@example.com>\nRCPT TO:<b@example.com>\nDATA\nSubject: S\n\nbody\n.")
}

func TestSendMailNoAuth(t *testing.T) {
	addr, _ := startServer(t, "8BITMIME", "")
	err := sendMail(context.Background(), addr, testAuth(), "from@example.com", []string{"a@example.com"}, nil)
	assert.ErrorContains(t, err, "doesn't support AUTH")
}

func TestSendMailContext(t *testing.T) {
	t.Run("deadline", func(t *testing.T) {
		addr, _ := startServer(t, "AUTH PLAIN", "MAIL")
		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		defer cancel()
		start := time.Now()
		err := sendMail(ctx, addr, testAuth(), "from@example.com", []string{"a@example.com"}, nil)
		assert.ErrorIs(t, err, context.DeadlineExceeded)
		assert.Less(t, time.Since(start), 5*time.Second)
	})
	t.Run("cancel", func(t *testing.T) {
		addr, _ := startServer(t, "AUTH PLAIN", "EHLO")
		ctx, cancel := context.WithCancel(context.Background())
		time.AfterFunc(50*time.Millisecond, cancel)
		err := sendMail(ctx, addr, testAuth(), "from@example.com", []string{"a@example.com"}, nil)
		assert.ErrorIs(t, err, context.Canceled)
	})
}
