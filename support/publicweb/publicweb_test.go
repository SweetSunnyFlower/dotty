package publicweb

import (
	"context"
	"testing"
)

func TestValidateURLRejectsPrivateAndNonHTTPAddresses(t *testing.T) {
	for _, raw := range []string{
		"ftp://example.com/file",
		"http://localhost/admin",
		"http://service.internal/",
		"http://127.0.0.1/",
		"http://10.0.0.8/",
		"http://169.254.169.254/latest/meta-data",
	} {
		if _, err := ValidateURL(context.Background(), raw); err == nil {
			t.Errorf("ValidateURL(%q) accepted a private or unsupported address", raw)
		}
	}
}

func TestValidateURLAcceptsPublicAddress(t *testing.T) {
	parsed, err := ValidateURL(context.Background(), "https://93.184.216.34/example")
	if err != nil {
		t.Fatalf("ValidateURL returned %v", err)
	}
	if parsed.Hostname() != "93.184.216.34" {
		t.Fatalf("hostname = %q", parsed.Hostname())
	}
}
