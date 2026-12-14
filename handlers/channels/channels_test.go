package channels

import (
	"testing"
	"time"
)

func TestSlackOAuthStateIsSignedAndExpires(t *testing.T) {
	state, err := signSlackState("client-secret", slackInstallState{
		Workspace: "workspace", User: "user", Origin: "https://dotty.test",
		Expires: time.Now().Add(time.Minute).Unix(),
	})
	if err != nil {
		t.Fatal(err)
	}
	decoded, ok := verifySlackState("client-secret", state)
	if !ok || decoded.Workspace != "workspace" || decoded.User != "user" {
		t.Fatalf("state = %#v, ok=%v", decoded, ok)
	}
	if _, ok := verifySlackState("wrong-secret", state); ok {
		t.Fatal("state accepted with wrong secret")
	}
	expired, err := signSlackState("client-secret", slackInstallState{
		Workspace: "workspace", User: "user", Origin: "https://dotty.test",
		Expires: time.Now().Add(-time.Minute).Unix(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := verifySlackState("client-secret", expired); ok {
		t.Fatal("expired state accepted")
	}
}
