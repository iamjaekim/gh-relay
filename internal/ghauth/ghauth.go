// Package ghauth checks that a GitHub token is available through the gh CLI
// configuration. Relay never reads credential files itself and never prints
// tokens: lookup is delegated to go-gh, which follows gh auth login,
// GH_TOKEN/GITHUB_TOKEN, GH_ENTERPRISE_TOKEN and GH_HOST.
package ghauth

import (
	"fmt"

	"github.com/cli/go-gh/v2/pkg/auth"
)

// TokenLookup returns a token and where it came from for a host.
type TokenLookup func(host string) (token string, source string)

// DefaultLookup uses the gh CLI configuration via go-gh.
func DefaultLookup(host string) (string, string) { return auth.TokenForHost(host) }

// DefaultHost returns the host gh would use (GH_HOST or github.com).
func DefaultHost() string {
	h, _ := auth.DefaultHost()
	return h
}

// Status describes whether authentication is available. It never contains the token.
type Status struct {
	Host   string `json:"host"`
	Source string `json:"source"`
}

// Error explains a missing login and how to fix it.
type Error struct {
	Host string
}

func (e *Error) Error() string {
	return fmt.Sprintf("not logged in to %s: run `gh auth login --hostname %s` and try again", e.Host, e.Host)
}

// Check reports whether a token is available for host without exposing it.
func Check(host string, lookup TokenLookup) (Status, error) {
	if lookup == nil {
		lookup = DefaultLookup
	}
	token, source := lookup(host)
	if token == "" {
		return Status{Host: host}, &Error{Host: host}
	}
	return Status{Host: host, Source: source}, nil
}
