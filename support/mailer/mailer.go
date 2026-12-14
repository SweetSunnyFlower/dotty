package mailer

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"strconv"
	"strings"
	"time"
)

type Message struct {
	To      []string
	Cc      []string
	Bcc     []string
	Subject string
	Text    string
}

type Transport interface {
	Send(ctx context.Context, config Config, envelope []string, data []byte) error
}

type Config struct {
	Host string
	Port int
	User string
	Pass string
	From string
}

type Client struct {
	Config    Config
	Transport Transport
}

type smtpTransport struct{}

func New(host string, port int, user, pass, from string) *Client {
	if port == 0 {
		port = 587
	}
	return &Client{
		Config: Config{
			Host: strings.TrimSpace(host),
			Port: port,
			User: strings.TrimSpace(user),
			Pass: pass,
			From: strings.TrimSpace(from),
		},
		Transport: smtpTransport{},
	}
}

func (c *Client) Configured() bool {
	return c != nil && c.Config.Host != "" && c.Config.From != ""
}

func (c *Client) Send(ctx context.Context, message Message) error {
	if !c.Configured() {
		return fmt.Errorf("SMTP 尚未配置")
	}
	from, err := mail.ParseAddress(c.Config.From)
	if err != nil {
		return fmt.Errorf("EMAIL_FROM 无效")
	}
	recipients, err := normalizeAddresses(append(append([]string{}, message.To...), append(message.Cc, message.Bcc...)...))
	if err != nil {
		return err
	}
	if len(message.To) == 0 {
		return fmt.Errorf("至少需要一个收件人")
	}
	if strings.ContainsAny(message.Subject, "\r\n") || strings.TrimSpace(message.Subject) == "" {
		return fmt.Errorf("邮件主题无效")
	}
	headers := []string{
		"From: " + from.String(),
		"To: " + strings.Join(message.To, ", "),
	}
	if len(message.Cc) > 0 {
		headers = append(headers, "Cc: "+strings.Join(message.Cc, ", "))
	}
	headers = append(headers,
		"Subject: "+mime.QEncoding.Encode("utf-8", message.Subject),
		"MIME-Version: 1.0",
		"Content-Type: text/plain; charset=UTF-8",
		"Content-Transfer-Encoding: base64",
		"Date: "+time.Now().UTC().Format(time.RFC1123Z),
	)
	body := base64.StdEncoding.EncodeToString([]byte(message.Text))
	data := []byte(strings.Join(headers, "\r\n") + "\r\n\r\n" + body + "\r\n")
	return c.Transport.Send(ctx, c.Config, recipients, data)
}

func (c *Client) SendVerification(ctx context.Context, to, name, link string) error {
	if !c.Configured() {
		return fmt.Errorf("SMTP 尚未配置，无法发送验证邮件")
	}
	if strings.TrimSpace(name) == "" {
		name = "用户"
	}
	text := fmt.Sprintf(
		"%s，你好：\n\n请点击下面的链接验证邮箱，链接一小时内有效：\n%s\n\n如果这不是你发起的操作，可以忽略本邮件。\n",
		name, link,
	)
	return c.Send(ctx, Message{
		To:      []string{to},
		Subject: "验证你的邮箱 · Dotty",
		Text:    text,
	})
}

func normalizeAddresses(values []string) ([]string, error) {
	seen := map[string]bool{}
	var result []string
	for _, raw := range values {
		for _, item := range strings.Split(raw, ",") {
			item = strings.TrimSpace(item)
			if item == "" {
				continue
			}
			if strings.ContainsAny(item, "\r\n") {
				return nil, fmt.Errorf("邮件地址包含非法字符")
			}
			address, err := mail.ParseAddress(item)
			if err != nil {
				return nil, fmt.Errorf("邮件地址无效：%s", item)
			}
			key := strings.ToLower(address.Address)
			if !seen[key] {
				seen[key] = true
				result = append(result, address.Address)
			}
		}
	}
	return result, nil
}

func (smtpTransport) Send(ctx context.Context, config Config, recipients []string, data []byte) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	default:
	}
	address := net.JoinHostPort(config.Host, strconv.Itoa(config.Port))
	var auth smtp.Auth
	if config.User != "" {
		auth = smtp.PlainAuth("", config.User, config.Pass, config.Host)
	}
	if config.Port == 465 {
		dialer := &net.Dialer{Timeout: 20 * time.Second}
		conn, err := tls.DialWithDialer(dialer, "tcp", address, &tls.Config{
			ServerName: config.Host,
			MinVersion: tls.VersionTLS12,
		})
		if err != nil {
			return fmt.Errorf("连接 SMTP 失败：%w", err)
		}
		client, err := smtp.NewClient(conn, config.Host)
		if err != nil {
			conn.Close()
			return err
		}
		defer client.Close()
		if auth != nil {
			if err := client.Auth(auth); err != nil {
				return fmt.Errorf("SMTP 认证失败")
			}
		}
		return sendSMTP(client, config.From, recipients, data)
	}
	client, err := smtp.Dial(address)
	if err != nil {
		return fmt.Errorf("连接 SMTP 失败：%w", err)
	}
	defer client.Close()
	if ok, _ := client.Extension("STARTTLS"); ok {
		if err := client.StartTLS(&tls.Config{
			ServerName: config.Host,
			MinVersion: tls.VersionTLS12,
		}); err != nil {
			return fmt.Errorf("SMTP STARTTLS 失败")
		}
	}
	if auth != nil {
		if err := client.Auth(auth); err != nil {
			return fmt.Errorf("SMTP 认证失败")
		}
	}
	return sendSMTP(client, config.From, recipients, data)
}

func sendSMTP(client *smtp.Client, from string, recipients []string, data []byte) error {
	address, err := mail.ParseAddress(from)
	if err != nil {
		return err
	}
	if err := client.Mail(address.Address); err != nil {
		return err
	}
	for _, recipient := range recipients {
		if err := client.Rcpt(recipient); err != nil {
			return err
		}
	}
	writer, err := client.Data()
	if err != nil {
		return err
	}
	if _, err := writer.Write(data); err != nil {
		writer.Close()
		return err
	}
	if err := writer.Close(); err != nil {
		return err
	}
	return nil
}
