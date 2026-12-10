package mail

import (
	"bufio"
	"context"
	"io"
	"mime"
	"mime/multipart"
	"net"
	"net/mail"
	"strings"
	"testing"
	"time"

	"github.com/Arman9128/go-backend-engineering/internal/config"
	"github.com/Arman9128/go-backend-engineering/internal/task"
)

// fakeSMTPServer accepts one plain-text SMTP session and returns the
// envelope and the message data.
func fakeSMTPServer(t *testing.T) (port int, result chan [3]string) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { listener.Close() })
	result = make(chan [3]string, 1)

	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		reader := bufio.NewReader(conn)
		write := func(line string) { io.WriteString(conn, line+"\r\n") }
		var from, to string
		var data strings.Builder
		write("220 fake ESMTP")
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				return
			}
			command := strings.TrimRight(line, "\r\n")
			switch {
			case strings.HasPrefix(command, "EHLO"), strings.HasPrefix(command, "HELO"):
				write("250 fake")
			case strings.HasPrefix(command, "MAIL FROM:"):
				from = command
				write("250 OK")
			case strings.HasPrefix(command, "RCPT TO:"):
				to = command
				write("250 OK")
			case command == "DATA":
				write("354 go ahead")
				for {
					dataLine, err := reader.ReadString('\n')
					if err != nil {
						return
					}
					if dataLine == ".\r\n" {
						break
					}
					data.WriteString(dataLine)
				}
				write("250 queued")
			case command == "QUIT":
				write("221 bye")
				result <- [3]string{from, to, data.String()}
				return
			default:
				write("250 OK")
			}
		}
	}()
	return listener.Addr().(*net.TCPAddr).Port, result
}

func TestSMTPSenderDeliversMultipartMessage(t *testing.T) {
	port, result := fakeSMTPServer(t)
	sender := NewSMTPSender(config.SMTPConfig{
		Host: "127.0.0.1", Port: port, Security: "none",
		From: "bot@example.com", FromName: "Task Platform",
	})

	err := sender.Send(context.Background(), Message{
		To:      "anna@example.com",
		Subject: "Привет, board",
		Text:    "Plain body with a long line " + strings.Repeat("x", 100),
		HTML:    "<p>HTML body</p>",
	})
	if err != nil {
		t.Fatalf("send: %v", err)
	}

	var got [3]string
	select {
	case got = <-result:
	case <-time.After(5 * time.Second):
		t.Fatal("server received nothing")
	}
	if got[0] != "MAIL FROM:<bot@example.com>" || !strings.HasPrefix(got[1], "RCPT TO:<anna@example.com>") {
		t.Fatalf("envelope = %q, %q", got[0], got[1])
	}

	message, err := mail.ReadMessage(strings.NewReader(got[2]))
	if err != nil {
		t.Fatalf("parse message: %v", err)
	}
	subject, err := new(mime.WordDecoder).DecodeHeader(message.Header.Get("Subject"))
	if err != nil || subject != "Привет, board" {
		t.Errorf("subject = %q, %v", subject, err)
	}
	if from := message.Header.Get("From"); from != `"Task Platform" <bot@example.com>` {
		t.Errorf("from = %q", from)
	}
	mediaType, params, err := mime.ParseMediaType(message.Header.Get("Content-Type"))
	if err != nil || mediaType != "multipart/alternative" {
		t.Fatalf("content type = %q, %v", mediaType, err)
	}
	parts := multipart.NewReader(message.Body, params["boundary"])
	var bodies []string
	for {
		part, err := parts.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("read part: %v", err)
		}
		body, _ := io.ReadAll(part) // multipart decodes quoted-printable
		bodies = append(bodies, part.Header.Get("Content-Type")+"|"+string(body))
	}
	if len(bodies) != 2 || !strings.Contains(bodies[0], strings.Repeat("x", 100)) ||
		!strings.HasPrefix(bodies[0], "text/plain") || !strings.HasSuffix(bodies[1], "<p>HTML body</p>") {
		t.Fatalf("parts = %q", bodies)
	}
}

func TestSMTPSenderRejectsBadInput(t *testing.T) {
	sender := NewSMTPSender(config.SMTPConfig{Host: "127.0.0.1", Port: 1, Security: "none", From: "bot@example.com"})
	for _, message := range []Message{
		{To: "Anna <anna@example.com>", Subject: "x"},
		{To: "anna@example.com", Subject: "x\r\nBcc: eve@example.com"},
	} {
		if err := sender.Send(context.Background(), message); err == nil {
			t.Errorf("Send(%+v) succeeded, want an error", message)
		}
	}
}

func TestSMTPSenderRequiresStartTLS(t *testing.T) {
	port, _ := fakeSMTPServer(t)
	sender := NewSMTPSender(config.SMTPConfig{Host: "127.0.0.1", Port: port, Security: "tls", From: "bot@example.com"})
	err := sender.Send(context.Background(), Message{To: "anna@example.com", Subject: "x"})
	if err == nil || !strings.Contains(err.Error(), "STARTTLS") {
		t.Fatalf("error = %v, want STARTTLS refusal", err)
	}
}

type recordingSender struct{ messages []Message }

func (r *recordingSender) Send(_ context.Context, message Message) error {
	r.messages = append(r.messages, message)
	return nil
}

func TestInvitationSenderEscapesUserText(t *testing.T) {
	recorder := &recordingSender{}
	sender := &InvitationSender{sender: recorder}
	err := sender.SendBoardInvitation(context.Background(), task.InvitationEmail{
		Invitation: task.BoardInvitation{
			Email:         "anna@example.com",
			BoardName:     "<script>alert(1)</script>\nBoard",
			Role:          "editor",
			InvitedByName: "Arman",
			ExpiresAt:     time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC),
		},
		AcceptURL: "http://localhost:3000/invite/abc",
	})
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	message := recorder.messages[0]
	if message.To != "anna@example.com" || strings.ContainsAny(message.Subject, "\r\n") {
		t.Errorf("message = %+v", message)
	}
	if strings.Contains(message.HTML, "<script>") || !strings.Contains(message.HTML, "&lt;script&gt;") {
		t.Error("board name is not escaped in the HTML body")
	}
	for _, body := range []string{message.Text, message.HTML} {
		if !strings.Contains(body, "http://localhost:3000/invite/abc") || !strings.Contains(body, "18 December 2026") {
			t.Errorf("body lacks the link or the expiry: %s", body)
		}
	}
}
