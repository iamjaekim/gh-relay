package ghapi

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/cli/go-gh/v2/pkg/api"
)

// MaxDownload caps a single log download.
const MaxDownload = 32 << 20

// ErrorKind classifies API failures so renderers can explain them (PRD 7.4).
type ErrorKind string

const (
	KindNotFound    ErrorKind = "not_found"    // deleted, expired, or not available yet
	KindNoAccess    ErrorKind = "no_access"    // 401/403 without a more specific reason
	KindSSORequired ErrorKind = "sso_required" // token not authorized for the org's SAML SSO
	KindRateLimited ErrorKind = "rate_limited"
	KindTimeout     ErrorKind = "timeout"
	KindNetwork     ErrorKind = "network"
	KindOther       ErrorKind = "other"
)

// Error is a classified API error. It never contains tokens or signed URLs.
type Error struct {
	Kind   ErrorKind
	Status int
	Path   string
	Hint   string
}

func (e *Error) Error() string {
	msg := fmt.Sprintf("%s (HTTP %d) for %s", e.Kind, e.Status, e.Path)
	if e.Hint != "" {
		msg += ": " + e.Hint
	}
	return msg
}

// KindOf returns the error kind, or KindOther.
func KindOf(err error) ErrorKind {
	var e *Error
	if errors.As(err, &e) {
		return e.Kind
	}
	return KindOther
}

func classify(resp *http.Response, path string) *Error {
	e := &Error{Status: resp.StatusCode, Path: path, Kind: KindOther}
	switch {
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone:
		e.Kind = KindNotFound
	case resp.Header.Get("X-GitHub-SSO") != "":
		e.Kind = KindSSORequired
		e.Hint = "authorize your gh token for this organization's SAML SSO, then retry (`gh auth refresh` may help)"
	case resp.StatusCode == http.StatusTooManyRequests || (resp.StatusCode == http.StatusForbidden && resp.Header.Get("X-RateLimit-Remaining") == "0"):
		e.Kind = KindRateLimited
		e.Hint = "GitHub API rate limit reached; wait and retry"
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		e.Kind = KindNoAccess
		e.Hint = "your gh login cannot read this; check repository access and token scopes"
	}
	return e
}

// Raw downloads log files. GitHub answers log requests with a redirect to a
// short-lived signed URL on another host. Raw never follows that redirect with
// the authenticated client: it reads the Location and fetches it with a plain
// client, so GitHub credentials never reach the storage host.
type Raw struct {
	Base     string       // API root ending in "/", e.g. https://api.github.com/
	Authed   *http.Client // adds GitHub auth
	Anon     *http.Client // no credentials
	MaxBytes int64
	// Timeout covers the API request, redirect and complete download together. Zero uses RequestTimeout.
	Timeout time.Duration
}

// APIBase returns the REST root for a host.
func APIBase(host string) string {
	h := strings.ToLower(host)
	switch {
	case h == "" || h == "github.com":
		return "https://api.github.com/"
	case strings.HasSuffix(h, ".ghe.com"):
		return "https://api." + h + "/"
	}
	return "https://" + h + "/api/v3/"
}

// NewRaw builds a downloader for host using gh credentials.
func NewRaw(host string) (*Raw, error) {
	c, err := api.NewHTTPClient(api.ClientOptions{Host: host})
	if err != nil {
		return nil, err
	}
	return &Raw{Base: APIBase(host), Authed: c, Anon: &http.Client{}, MaxBytes: MaxDownload}, nil
}

// Download fetches path (relative to the API root) and returns the body.
func (r *Raw) Download(path string) ([]byte, error) {
	timeout := r.Timeout
	if timeout <= 0 {
		timeout = RequestTimeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	authed := *r.Authed
	authed.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.Base+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := authed.Do(req)
	if err != nil {
		return nil, downloadError(ctx, path)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode >= 300 && resp.StatusCode < 400:
		loc := resp.Header.Get("Location")
		if loc == "" {
			return nil, &Error{Kind: KindOther, Status: resp.StatusCode, Path: path, Hint: "redirect without location"}
		}
		return r.fetchSigned(ctx, loc, path)
	case resp.StatusCode == http.StatusOK:
		return r.readLog(ctx, resp.Body, path)
	}
	return nil, classify(resp, path)
}

func (r *Raw) fetchSigned(ctx context.Context, loc, path string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, loc, nil)
	if err != nil {
		return nil, &Error{Kind: KindOther, Path: path, Hint: "bad download location"}
	}
	resp, err := r.Anon.Do(req)
	if err != nil {
		return nil, downloadError(ctx, path)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		// The storage host answers 404 when a job log is not assembled yet.
		return nil, classify(resp, path)
	}
	return r.readLog(ctx, resp.Body, path)
}

func (r *Raw) read(body io.Reader) ([]byte, error) {
	max := r.MaxBytes
	if max <= 0 {
		max = MaxDownload
	}
	return io.ReadAll(io.LimitReader(body, max))
}

// Never expose a signed URL or return a partial body as complete evidence.
func downloadError(ctx context.Context, path string) *Error {
	if ctx.Err() == context.DeadlineExceeded {
		return &Error{Kind: KindTimeout, Path: path, Hint: "log request timed out; retry or open this run on GitHub"}
	}
	return &Error{Kind: KindNetwork, Path: path, Hint: "network error downloading the log"}
}
func (r *Raw) readLog(ctx context.Context, body io.Reader, path string) ([]byte, error) {
	b, err := r.read(body)
	if err != nil {
		return nil, downloadError(ctx, path)
	}
	return b, nil
}
