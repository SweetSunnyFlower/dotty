package backendauth

import (
	"context"
	"crypto/hmac"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.laravel.com/auth"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"
	"app/services"
	"app/support/signing"
)

const (
	HeaderUserID    = signing.HeaderUserID
	HeaderTimestamp = signing.HeaderTimestamp
	HeaderSignature = signing.HeaderSignature
)

const signatureWindow = 5 * time.Minute

// User verifies signed backend headers and returns the acting user for auth.Via.
func User(r *web.Request) (*models.User, error) {
	secret := services.From(r).BackendAuthSecret
	if secret == "" {
		return nil, web.Errorf(http.StatusServiceUnavailable, "后端认证桥尚未配置。")
	}

	userID := strings.TrimSpace(r.Header.Get(HeaderUserID))
	timestamp := strings.TrimSpace(r.Header.Get(HeaderTimestamp))
	signature := strings.TrimSpace(r.Header.Get(HeaderSignature))
	if userID == "" || timestamp == "" || signature == "" {
		return nil, web.Errorf(http.StatusUnauthorized, "缺少受信任的身份签名。")
	}
	if _, err := uuid.Parse(userID); err != nil {
		return nil, web.Errorf(http.StatusUnauthorized, "身份标识无效。")
	}

	unix, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil {
		return nil, web.Errorf(http.StatusUnauthorized, "身份签名时间无效。")
	}
	signedAt := time.Unix(unix, 0)
	if delta := date.Now(r).Sub(signedAt); delta > signatureWindow || delta < -signatureWindow {
		return nil, web.Errorf(http.StatusUnauthorized, "身份签名已过期。")
	}

	expected := Signature(secret, userID, timestamp, r.Method, r.URL.RequestURI())
	if !hmac.Equal([]byte(signature), []byte(expected)) {
		return nil, web.Errorf(http.StatusUnauthorized, "身份签名无效。")
	}
	user, err := model.Find[models.User](r, userID)
	if err != nil {
		if db.IsNotFound(err) {
			return nil, web.Errorf(http.StatusUnauthorized, "用户不存在。")
		}
		return nil, err
	}
	return &user, nil
}

func Signature(secret, userID, timestamp, method, requestURI string) string {
	return signing.Signature(secret, userID, timestamp, method, requestURI)
}

func Sign(secret, userID, method, requestURI string, at time.Time) (string, string) {
	return signing.Sign(secret, userID, method, requestURI, at)
}

func UserID(ctx context.Context) string {
	user := auth.User[models.User](ctx)
	if user == nil {
		return ""
	}
	return user.ID
}
