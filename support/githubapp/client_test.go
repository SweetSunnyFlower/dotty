package githubapp

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"strings"
	"testing"
)

func TestClientHasRequestTimeout(t *testing.T) {
	client := New(Config{})
	if client.timeout <= 0 {
		t.Fatal("GitHub client must have an overall request timeout")
	}
}

func testPrivateKey(t *testing.T) string {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}))
}

func TestValidateConfig(t *testing.T) {
	valid := Config{
		AppID:         "123456",
		Slug:          "dotty-local",
		PrivateKey:    testPrivateKey(t),
		ClientID:      "Iv1.example",
		ClientSecret:  "client-secret",
		WebhookSecret: "webhook-secret",
	}
	if err := ValidateConfig(valid); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}

	invalid := []Config{
		{},
		{AppID: "not-a-number", Slug: valid.Slug, PrivateKey: valid.PrivateKey, ClientID: valid.ClientID, ClientSecret: valid.ClientSecret, WebhookSecret: valid.WebhookSecret},
		{AppID: valid.AppID, Slug: "bad slug", PrivateKey: valid.PrivateKey, ClientID: valid.ClientID, ClientSecret: valid.ClientSecret, WebhookSecret: valid.WebhookSecret},
		{AppID: valid.AppID, Slug: valid.Slug, PrivateKey: "not a key", ClientID: valid.ClientID, ClientSecret: valid.ClientSecret, WebhookSecret: valid.WebhookSecret},
		{AppID: valid.AppID, Slug: valid.Slug, PrivateKey: valid.PrivateKey, ClientID: "", ClientSecret: valid.ClientSecret, WebhookSecret: valid.WebhookSecret},
		{AppID: valid.AppID, Slug: valid.Slug, PrivateKey: valid.PrivateKey, ClientID: valid.ClientID, ClientSecret: "", WebhookSecret: valid.WebhookSecret},
		{AppID: valid.AppID, Slug: valid.Slug, PrivateKey: valid.PrivateKey, ClientID: valid.ClientID, ClientSecret: valid.ClientSecret, WebhookSecret: ""},
	}
	for _, config := range invalid {
		if err := ValidateConfig(config); err == nil {
			t.Fatalf("invalid config accepted: %#v", config)
		}
	}
	if !strings.Contains(ValidateConfig(invalid[4]).Error(), "Client ID") {
		t.Fatalf("unexpected error: %v", ValidateConfig(invalid[4]))
	}
}
