package feature_test

import (
	"testing"

	"app/tests"
)

func TestTheWelcomePageRenders(t *testing.T) {
	client := tests.New(t)

	client.Get("/").AssertOK().AssertInertia("Landing").
		AssertProp("signedIn", false).
		AssertProp("auth.user", nil)
}
