// Package buildinfo holds version metadata injected at build time.
package buildinfo

// Set with -ldflags "-X github.com/iamjaekim/gh-relay/internal/buildinfo.Version=...".
var (
	Version = "dev"
	Commit  = "none"
)

// String returns a short human-readable version line.
func String() string {
	return "gh-relay " + Version + " (" + Commit + ")"
}
