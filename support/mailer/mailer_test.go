package mailer

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"go.laravel.com/mail"
)

func TestSMTPSendsRenderedMail(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	messages := make(chan string, 1)
	go func() {
		connection, err := listener.Accept()
		if err != nil {
			return
		}
		defer connection.Close()
		reader := bufio.NewReader(connection)
		_, _ = fmt.Fprint(connection, "220 localhost ESMTP\r\n")
		var message strings.Builder
		inData := false
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				return
			}
			line = strings.TrimRight(line, "\r\n")
			if inData {
				if line == "." {
					inData = false
					messages <- message.String()
					_, _ = fmt.Fprint(connection, "250 queued\r\n")
					continue
				}
				message.WriteString(line + "\r\n")
				continue
			}
			command := strings.ToUpper(line)
			switch {
			case strings.HasPrefix(command, "EHLO"), strings.HasPrefix(command, "HELO"):
				_, _ = fmt.Fprint(connection, "250-localhost\r\n250 8BITMIME\r\n")
			case strings.HasPrefix(command, "DATA"):
				inData = true
				_, _ = fmt.Fprint(connection, "354 end data\r\n")
			case strings.HasPrefix(command, "QUIT"):
				_, _ = fmt.Fprint(connection, "221 bye\r\n")
				return
			default:
				_, _ = fmt.Fprint(connection, "250 OK\r\n")
			}
		}
	}()

	transport := &SMTP{Host: "127.0.0.1", Port: listener.Addr().(*net.TCPAddr).Port}
	err = transport.Send(context.Background(), &mail.Email{
		ID:      "test-message",
		From:    mail.Addr("verify@example.com", "Dotty"),
		To:      []mail.Address{mail.Addr("new@example.com")},
		Subject: "验证你的邮箱",
		Text:    "hello",
	})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case raw := <-messages:
		if !strings.Contains(raw, "To: new@example.com") || !strings.Contains(raw, "Subject:") {
			t.Fatalf("unexpected message: %s", raw)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for SMTP message")
	}
}
