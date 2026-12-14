package backendauth

import (
	"context"
	"crypto/hmac"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.laravel.com/date"
	"go.laravel.com/web"

	"app/services"
	"app/support/api"
	"app/support/signing"
)

const (
	HeaderUserID    = signing.HeaderUserID
	HeaderTimestamp = signing.HeaderTimestamp
	HeaderSignature = signing.HeaderSignature
)

const signatureWindow = 5 * time.Minute

type userIDKey struct{}

type Verify struct{}

func (Verify) Handle(r *web.Request, next web.Next) *web.Response {
	secret := services.From(r).BackendAuthSecret
	if secret == "" {
		return api.Error(http.StatusServiceUnavailable, "后端认证桥尚未配置。")
	}

	userID := strings.TrimSpace(r.Header.Get(HeaderUserID))
	timestamp := strings.TrimSpace(r.Header.Get(HeaderTimestamp))
	signature := strings.TrimSpace(r.Header.Get(HeaderSignature))
	if userID == "" || timestamp == "" || signature == "" {
		return api.Error(http.StatusUnauthorized, "缺少受信任的身份签名。")
	}
	if _, err := uuid.Parse(userID); err != nil {
		return api.Error(http.StatusUnauthorized, "身份标识无效。")
	}

	unix, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil {
		return api.Error(http.StatusUnauthorized, "身份签名时间无效。")
	}
	signedAt := time.Unix(unix, 0)
	if delta := date.Now(r).Sub(signedAt); delta > signatureWindow || delta < -signatureWindow {
		return api.Error(http.StatusUnauthorized, "身份签名已过期。")
	}

	expected := Signature(secret, userID, timestamp, r.Method, r.URL.RequestURI())
	if !hmac.Equal([]byte(signature), []byte(expected)) {
		return api.Error(http.StatusUnauthorized, "身份签名无效。")
	}

	return next(r.WithContext(context.WithValue(r.Context(), userIDKey{}, userID)))
}

func Signature(secret, userID, timestamp, method, requestURI string) string {
	return signing.Signature(secret, userID, timestamp, method, requestURI)
}

func Sign(secret, userID, method, requestURI string, at time.Time) (string, string) {
	return signing.Sign(secret, userID, method, requestURI, at)
}

func UserID(ctx context.Context) string {
	userID, _ := ctx.Value(userIDKey{}).(string)
	return userID
}

func WithUserID(ctx context.Context, userID string) context.Context {
	return context.WithValue(ctx, userIDKey{}, userID)
}
