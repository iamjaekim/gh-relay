// Package ghapi is the thin GitHub REST layer. It delegates auth and host
// selection to go-gh.
package ghapi

import (
	"github.com/cli/go-gh/v2/pkg/api"
	"time"
)

// RequestTimeout bounds one REST request, including its response body.
const RequestTimeout = 20 * time.Second

// Getter decodes a JSON REST response for a path relative to the API root.
type Getter interface {
	Get(path string, v interface{}) error
}

// New returns a REST client for host using the gh CLI's credentials.
func New(host string) (*api.RESTClient, error) {
	return api.NewRESTClient(api.ClientOptions{Host: host, Timeout: RequestTimeout})
}
