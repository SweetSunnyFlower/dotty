package signing

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"time"
)

const (
	HeaderUserID    = "X-Dotty-User-ID"
	HeaderTimestamp = "X-Dotty-Timestamp"
	HeaderSignature = "X-Dotty-Signature"
)

func Signature(secret, userID, timestamp, method, requestURI string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(userID))
	mac.Write([]byte("\n"))
	mac.Write([]byte(timestamp))
	mac.Write([]byte("\n"))
	mac.Write([]byte(method))
	mac.Write([]byte("\n"))
	mac.Write([]byte(requestURI))
	return hex.EncodeToString(mac.Sum(nil))
}

func Sign(secret, userID, method, requestURI string, at time.Time) (string, string) {
	timestamp := strconv.FormatInt(at.Unix(), 10)
	return timestamp, Signature(secret, userID, timestamp, method, requestURI)
}
