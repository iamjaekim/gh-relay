package ghauth

import (
	"errors"
	"strings"
	"testing"
)

func TestCheckMissingToken(t *testing.T) {
	_, err := Check("github.com", func(string) (string, string) { return "", "" })
	var authErr *Error
	if !errors.As(err, &authErr) {
		t.Fatalf("want *Error, got %v", err)
	}
	if !strings.Contains(err.Error(), "gh auth login --hostname github.com") {
		t.Fatalf("missing next step: %q", err.Error())
	}
}

func TestCheckNeverExposesToken(t *testing.T) {
	const secret = "ghp_secretvalue"
	st, err := Check("ghe.example.com", func(string) (string, string) { return secret, "keyring" })
	if err != nil {
		t.Fatal(err)
	}
	if st.Source != "keyring" || st.Host != "ghe.example.com" {
		t.Fatalf("unexpected status %+v", st)
	}
	if strings.Contains(st.Source+st.Host, secret) {
		t.Fatal("token leaked into status")
	}
}
