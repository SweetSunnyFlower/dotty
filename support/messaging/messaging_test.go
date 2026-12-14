package messaging

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestSlackTokenEncryptionRoundTrip(t *testing.T) {
	key := strings.Repeat("ab", 32)
	client := NewSlack("client", "secret", "signing", key)
	encrypted, err := client.EncryptToken("xoxb-example-token")
	if err != nil {
		t.Fatal(err)
	}
	if encrypted.Data == "xoxb-example-token" || encrypted.IV == "" || encrypted.Tag == "" {
		t.Fatalf("token was not encrypted: %#v", encrypted)
	}
	plain, err := client.DecryptToken(*encrypted)
	if err != nil {
		t.Fatal(err)
	}
	if plain != "xoxb-example-token" {
		t.Fatalf("got %q", plain)
	}
}

func TestSlackSignatureRejectsTampering(t *testing.T) {
	client := NewSlack("client", "secret", "signing-secret", strings.Repeat("01", 32))
	timestamp := strconv.FormatInt(time.Now().Unix(), 10)
	body := []byte(`{"type":"event_callback"}`)
	mac := hmac.New(sha256.New, []byte("signing-secret"))
	mac.Write([]byte("v0:" + timestamp + ":"))
	mac.Write(body)
	signature := "v0=" + hex.EncodeToString(mac.Sum(nil))
	if !client.VerifySignature(timestamp, signature, body) {
		t.Fatal("valid signature rejected")
	}
	if client.VerifySignature(timestamp, signature, append(body, ' ')) {
		t.Fatal("tampered payload accepted")
	}
	if client.VerifySignature("1", signature, body) {
		t.Fatal("stale timestamp accepted")
	}
}

func TestTelegramSecretComparison(t *testing.T) {
	if !ValidTelegramSecret("secret", "secret") {
		t.Fatal("matching secret rejected")
	}
	if ValidTelegramSecret("secret", "secrex") || ValidTelegramSecret("", "") {
		t.Fatal("invalid Telegram secret accepted")
	}
}
