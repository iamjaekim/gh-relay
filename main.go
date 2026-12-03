// Command gh-relay is a GitHub CLI extension that shows why GitHub Actions
// failed for the commit you are working on.
package main

import (
	"os"

	"github.com/iamjaekim/gh-relay/internal/cli"
)

func main() {
	os.Exit(cli.Main(os.Args[1:], os.Stdout, os.Stderr))
}
