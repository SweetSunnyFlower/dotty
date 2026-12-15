package verification

import (
	"context"
	"fmt"
	"strings"

	"go.laravel.com/auth"
	"go.laravel.com/mail"
	"go.laravel.com/web"

	"app/models"
)

// Send delivers a framework-signed verification link with the application's mailer.
func Send(r *web.Request, user *models.User) error {
	return auth.SendVerificationLinkWith(r, user, func(ctx context.Context, user *models.User, link string) error {
		name := strings.TrimSpace(user.Name)
		if name == "" {
			name = "用户"
		}
		text := fmt.Sprintf(
			"%s，你好：\n\n请点击下面的链接验证邮箱，链接一小时内有效：\n%s\n\n如果这不是你发起的操作，可以忽略本邮件。\n",
			name, link,
		)
		return mail.To(user).Queue(ctx, mail.Message{Subject: "验证你的邮箱 · Dotty", Text: text})
	})
}
