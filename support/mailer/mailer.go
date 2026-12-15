package mailer

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/smtp"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/mail"
)

// SMTP implements Laravel's mail.Transport and sends rendered emails over SMTP.
type SMTP struct {
	Host string
	Port int
	User string
	Pass string
}

func (t *SMTP) Send(ctx context.Context, email *mail.Email) error {
	if t == nil || strings.TrimSpace(t.Host) == "" {
		return errors.New("SMTP 尚未配置：请设置 MAIL_HOST，或使用 MAIL_MAILER=qq")
	}
	if email == nil {
		return errors.New("邮件内容为空")
	}
	if len(email.To) == 0 {
		return errors.New("至少需要一个收件人")
	}
	recipients := make([]string, 0, len(email.To)+len(email.CC)+len(email.BCC))
	for _, group := range [][]mail.Address{email.To, email.CC, email.BCC} {
		for _, address := range group {
			if value := strings.TrimSpace(address.Email); value != "" {
				recipients = append(recipients, value)
			}
		}
	}
	if len(recipients) == 0 {
		return errors.New("没有有效的收件人")
	}
	data, err := email.MIME(ctx)
	if err != nil {
		return fmt.Errorf("生成邮件内容失败：%w", err)
	}
	return t.send(ctx, email.From.Email, recipients, data)
}

func (t *SMTP) send(ctx context.Context, sender string, recipients []string, data []byte) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	default:
	}
	host := strings.TrimSpace(t.Host)
	port := t.Port
	if port == 0 {
		port = 587
	}
	address := net.JoinHostPort(host, strconv.Itoa(port))
	dialer := &net.Dialer{Timeout: 20 * time.Second}
	var (
		conn net.Conn
		err  error
	)
	if port == 465 {
		conn, err = tls.DialWithDialer(dialer, "tcp", address, &tls.Config{
			ServerName: host,
			MinVersion: tls.VersionTLS12,
		})
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", address)
	}
	if err != nil {
		return fmt.Errorf("连接 SMTP 失败：%w", err)
	}
	client, err := smtp.NewClient(conn, host)
	if err != nil {
		conn.Close()
		return err
	}
	defer client.Close()
	if port != 465 {
		if ok, _ := client.Extension("STARTTLS"); ok {
			if err := client.StartTLS(&tls.Config{
				ServerName: host,
				MinVersion: tls.VersionTLS12,
			}); err != nil {
				return fmt.Errorf("SMTP STARTTLS 失败：%w", err)
			}
		}
	}
	if user := strings.TrimSpace(t.User); user != "" {
		auth := smtp.PlainAuth("", user, t.Pass, host)
		if err := client.Auth(auth); err != nil {
			return fmt.Errorf("SMTP 认证失败：%w", err)
		}
	}
	if err := sendSMTP(client, sender, recipients, data); err != nil {
		return err
	}
	return client.Quit()
}

func sendSMTP(client *smtp.Client, sender string, recipients []string, data []byte) error {
	if err := client.Mail(sender); err != nil {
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
	return writer.Close()
}
