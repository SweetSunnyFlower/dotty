package feature_test

import (
	"bufio"
	"encoding/base64"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"app/tests"
)

func TestRegisterRequiresConfirmationAndVerifiedEmail(t *testing.T) {
	smtp := startFakeSMTP(t)
	client := tests.New(t, laraveltest.Env(map[string]string{
		"SMTP_HOST":       "127.0.0.1",
		"SMTP_PORT":       strconv.Itoa(smtp.port),
		"EMAIL_FROM":      "verify@example.com",
		"SMTP_USER":       "",
		"SMTP_PASS":       "",
		"APP_URL":         "http://localhost:8000",
		"CHAT_PUBLIC_URL": "",
	}))

	mismatch := client.PostJSON("/register", map[string]any{
		"name": "新用户", "email": "new@example.com",
		"password": "correct-horse", "confirmPassword": "different-horse",
	})
	mismatch.AssertStatus(http.StatusUnprocessableEntity)

	registered := client.PostJSON("/register", map[string]any{
		"name": "新用户", "email": "new@example.com",
		"password": "correct-horse", "confirmPassword": "correct-horse",
	})
	registered.AssertOK()
	firstMail := smtp.nextMail(t)
	if !strings.Contains(firstMail, "To: new@example.com") {
		t.Fatalf("verification recipient missing: %s", firstMail)
	}

	unverified := client.PostJSON("/login", map[string]any{
		"email": "new@example.com", "password": "correct-horse",
	})
	unverified.AssertStatus(http.StatusForbidden)
	secondMail := smtp.nextMail(t)
	token := verificationToken(t, secondMail)

	client.Get("/auth/verify?token=" + url.QueryEscape(token)).AssertRedirect("/workspace")
	verified, err := db.SelectOne[bool](client.Context(),
		`select email_verified from public."user" where email = ?`, "new@example.com")
	if err != nil || !verified {
		t.Fatalf("email_verified=%v err=%v", verified, err)
	}

	client.Post("/logout", nil).AssertRedirect("/login")
	client.PostJSON("/login", map[string]any{
		"email": "new@example.com", "password": "wrong-password",
	}).AssertStatus(http.StatusUnauthorized)
	client.PostJSON("/login", map[string]any{
		"email": "new@example.com", "password": "correct-horse", "next": "/workspace",
	}).AssertOK()
	userID, err := db.SelectOne[string](client.Context(),
		`select id::text from public."user" where email = ?`, "new@example.com")
	if err != nil {
		t.Fatal(err)
	}
	workspaceID := createWorkspace(t, client, userID, "认证后的办公室")
	channels := client.Get("/api/browser/v1/workspaces/" + workspaceID + "/channels").AssertOK().
		JSON[map[string]any]()
	if ok, _ := channels["ok"].(bool); !ok {
		t.Fatalf("authenticated channel endpoint returned %#v", channels)
	}
}

func verificationToken(t *testing.T, raw string) string {
	t.Helper()
	_, encoded, ok := strings.Cut(raw, "\r\n\r\n")
	if !ok {
		t.Fatalf("mail has no body: %q", raw)
	}
	encoded = strings.ReplaceAll(strings.TrimSpace(encoded), "\r\n", "")
	decoded, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatalf("decode verification mail: %v", err)
	}
	match := regexp.MustCompile(`token=([A-Za-z0-9_-]+)`).FindSubmatch(decoded)
	if len(match) != 2 {
		t.Fatalf("verification token missing from mail: %s", decoded)
	}
	return string(match[1])
}

type fakeSMTP struct {
	listener net.Listener
	port     int
	messages chan string
}

func startFakeSMTP(t *testing.T) *fakeSMTP {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := &fakeSMTP{
		listener: listener,
		port:     listener.Addr().(*net.TCPAddr).Port,
		messages: make(chan string, 8),
	}
	t.Cleanup(func() { _ = listener.Close() })
	go server.serve()
	return server
}

func (s *fakeSMTP) serve() {
	for {
		connection, err := s.listener.Accept()
		if err != nil {
			return
		}
		go s.handle(connection)
	}
}

func (s *fakeSMTP) handle(connection net.Conn) {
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
				select {
				case s.messages <- message.String():
				default:
				}
				message.Reset()
				_, _ = fmt.Fprint(connection, "250 queued\r\n")
				continue
			}
			message.WriteString(line)
			message.WriteString("\r\n")
			continue
		}
		command := strings.ToUpper(line)
		switch {
		case strings.HasPrefix(command, "EHLO"), strings.HasPrefix(command, "HELO"):
			_, _ = fmt.Fprint(connection, "250-localhost\r\n250 8BITMIME\r\n")
		case strings.HasPrefix(command, "DATA"):
			inData = true
			_, _ = fmt.Fprint(connection, "354 end data with <CR><LF>.<CR><LF>\r\n")
		case strings.HasPrefix(command, "QUIT"):
			_, _ = fmt.Fprint(connection, "221 bye\r\n")
			return
		default:
			_, _ = fmt.Fprint(connection, "250 OK\r\n")
		}
	}
}

func (s *fakeSMTP) nextMail(t *testing.T) string {
	t.Helper()
	select {
	case message := <-s.messages:
		return message
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for SMTP message")
		return ""
	}
}
