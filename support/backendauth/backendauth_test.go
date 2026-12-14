package backendauth

import "testing"

func TestSignatureMatchesTheFrontendVector(t *testing.T) {
	signature := Signature(
		"test-secret",
		"2fccb4b9-5729-45fb-9c9a-48ea67b76d68",
		"1700000000",
		"POST",
		"/api/v1/workspaces",
	)
	const expected = "cc68aed3c0e9958a05369c63946229c309ab114d74b9c649576fcc168a938c94"
	if signature != expected {
		t.Fatalf("signature = %s, want %s", signature, expected)
	}
}
