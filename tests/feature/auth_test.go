package feature_test

import (
	"bufio"
	"fmt"
	"io"
	"mime/quotedprintable"
	"net"
	"net/http"
	"net/mail"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/laraveltest"

	"app/models"
	"app/support/authhash"
	"app/tests"
)

func TestRegisterRequiresConfirmationAndVerifiedEmail(t *testing.T) {
	smtp := startFakeSMTP(t)
	client := tests.New(t, laraveltest.Env(map[string]string{
		"BACKEND_SHARED_SECRET": testBackendSecret,
		"QUEUE_CONNECTION":      "sync",
		"MAIL_MAILER":           "email",
		"MAIL_FROM_ADDRESS":     "verify@example.com",
		"MAIL_FROM_NAME":        "Dotty",
		"MAIL_HOST":             "127.0.0.1",
		"MAIL_PORT":             strconv.Itoa(smtp.port),
		"MAIL_USERNAME":         "",
		"MAIL_PASSWORD":         "",
		"APP_URL":               "http://localhost:8000",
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
	storedPassword, err := db.SelectOne[string](client.Context(),
		`select a.password from public.account a
		 join public."user" u on u.id = a.user_id
		 where u.email = 'new@example.com' and a.provider_id = 'credential'`)
	if err != nil || !strings.HasPrefix(storedPassword, "$2y$") || !hash.Check("correct-horse", storedPassword) {
		t.Fatalf("registered password was not hashed with Laravel Go: %q, err=%v", storedPassword, err)
	}
	firstMail := smtp.nextMail(t)
	first := readMail(t, firstMail)
	if !strings.Contains(first.Header.Get("To"), "new@example.com") || !strings.Contains(first.Header.Get("From"), "verify@example.com") {
		t.Fatalf("verification recipient missing: %s", firstMail)
	}
	verifyPath := verificationPath(t, firstMail)
	client.Get("/workspace").AssertInertia("Auth/VerifyEmail").AssertProp("email", "new@example.com")
	client.Get(verifyPath).AssertInertia("Workspace/New")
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
	channelsURI := "/api/v1/workspaces/" + workspaceID + "/channels"
	channels := signed(client, userID, http.MethodGet, channelsURI).GetJSON(channelsURI).AssertOK().
		JSON[map[string]any]()
	if ok, _ := channels["ok"].(bool); !ok {
		t.Fatalf("authenticated channel endpoint returned %#v", channels)
	}
}

func TestLegacyScryptLoginMigratesToFrameworkHash(t *testing.T) {
	client := tests.New(t)
	legacyHash, err := authhash.Hash("legacy-password")
	if err != nil {
		t.Fatal(err)
	}
	userID, err := db.SelectOne[string](client.Context(),
		`insert into public."user" (name, email, email_verified)
		 values ('Legacy User', 'legacy@example.com', true) returning id::text`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(client.Context(),
		`insert into public.account (account_id, provider_id, user_id, password)
		 values (?, 'credential', cast(? as uuid), ?)`,
		userID, userID, legacyHash,
	); err != nil {
		t.Fatal(err)
	}

	client.PostJSON("/login", map[string]any{
		"email": "legacy@example.com", "password": "legacy-password",
	}).AssertOK()
	migrated, err := db.SelectOne[string](client.Context(),
		`select password from public.account
		 where user_id = cast(? as uuid) and provider_id = 'credential'`, userID)
	if err != nil || !strings.HasPrefix(migrated, "$2y$") || !hash.Check("legacy-password", migrated) {
		t.Fatalf("legacy password was not upgraded: %q, err=%v", migrated, err)
	}

	client.Post("/logout", nil).AssertRedirect("/login")
	client.PostJSON("/login", map[string]any{
		"email": "legacy@example.com", "password": "legacy-password",
	}).AssertOK()
}

func TestRememberTokenPersistsForFrameworkAuth(t *testing.T) {
	client := tests.New(t)
	userID := createUser(t, client, "remember@example.com")
	provider := models.Users{}
	user := &models.User{ID: userID}
	if err := provider.UpdateRememberToken(client.Context(), user, "remember-token"); err != nil {
		t.Fatal(err)
	}
	loaded, err := provider.Find(client.Context(), userID)
	if err != nil || loaded == nil || loaded.AuthRememberToken() != "remember-token" {
		t.Fatalf("remember token was not persisted: %#v, err=%v", loaded, err)
	}
	if err := provider.UpdateRememberToken(client.Context(), loaded, ""); err != nil {
		t.Fatal(err)
	}
	cleared, err := provider.Find(client.Context(), userID)
	if err != nil || cleared == nil || cleared.AuthRememberToken() != "" {
		t.Fatalf("remember token was not cleared: %#v, err=%v", cleared, err)
	}
}

func verificationPath(t *testing.T, raw string) string {
	t.Helper()
	message := readMail(t, raw)
	body, err := io.ReadAll(quotedprintable.NewReader(message.Body))
	if err != nil {
		t.Fatalf("decode verification mail: %v", err)
	}
	match := regexp.MustCompile(`(?:https?://[^/\s]+)?(/email/verify/[0-9a-fA-F-]+/[0-9a-fA-F]+\?[^\s<]+)`).FindSubmatch(body)
	if len(match) != 2 {
		t.Fatalf("verification link missing from mail: %s", body)
	}
	return string(match[1])
}

func readMail(t *testing.T, raw string) *mail.Message {
	t.Helper()
	message, err := mail.ReadMessage(strings.NewReader(raw))
	if err != nil {
		t.Fatalf("parse mail: %v\n%s", err, raw)
	}
	return message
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
