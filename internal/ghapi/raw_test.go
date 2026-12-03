package ghapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type authRT struct{ base http.RoundTripper }

func (a authRT) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "token secret")
	return a.base.RoundTrip(r)
}

func TestRedirectDoesNotForwardAuth(t *testing.T) {
	var storageAuth string
	storage := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		storageAuth = r.Header.Get("Authorization")
		w.Write([]byte("line1\nline2\n"))
	}))
	defer storage.Close()
	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			t.Error("API request must be authenticated")
		}
		http.Redirect(w, r, storage.URL+"/signed?sig=abc", http.StatusFound)
	}))
	defer apiSrv.Close()
	raw := &Raw{Base: apiSrv.URL + "/", Authed: &http.Client{Transport: authRT{http.DefaultTransport}}, Anon: &http.Client{}}
	body, err := raw.Download("repos/o/r/actions/jobs/1/logs")
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "line1\nline2\n" {
		t.Fatalf("body %q", body)
	}
	if storageAuth != "" {
		t.Fatalf("credentials leaked to storage host: %q", storageAuth)
	}
}

func TestClassify(t *testing.T) {
	cases := []struct {
		status int
		hdr    map[string]string
		want   ErrorKind
	}{
		{404, nil, KindNotFound},
		{410, nil, KindNotFound},
		{403, map[string]string{"X-GitHub-SSO": "required; url=https://x"}, KindSSORequired},
		{403, map[string]string{"X-RateLimit-Remaining": "0"}, KindRateLimited},
		{429, nil, KindRateLimited},
		{403, nil, KindNoAccess},
		{500, nil, KindOther},
	}
	for _, c := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			for k, v := range c.hdr {
				w.Header().Set(k, v)
			}
			w.WriteHeader(c.status)
		}))
		raw := &Raw{Base: srv.URL + "/", Authed: &http.Client{}, Anon: &http.Client{}}
		_, err := raw.Download("x")
		if KindOf(err) != c.want {
			t.Errorf("status %d %v: got %s want %s", c.status, c.hdr, KindOf(err), c.want)
		}
		srv.Close()
	}
}

func TestSignedURLNotInError(t *testing.T) {
	storage := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(404) }))
	defer storage.Close()
	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, storage.URL+"/signed?sig=SECRETSIG", http.StatusFound)
	}))
	defer apiSrv.Close()
	raw := &Raw{Base: apiSrv.URL + "/", Authed: &http.Client{}, Anon: &http.Client{}}
	_, err := raw.Download("repos/o/r/actions/jobs/1/logs")
	if KindOf(err) != KindNotFound {
		t.Fatalf("want not_found, got %v", err)
	}
	if strings.Contains(err.Error(), "SECRETSIG") {
		t.Fatal("signed URL leaked into error")
	}
}

func TestAPIBase(t *testing.T) {
	for in, want := range map[string]string{
		"github.com":      "https://api.github.com/",
		"acme.ghe.com":    "https://api.acme.ghe.com/",
		"git.example.com": "https://git.example.com/api/v3/",
	} {
		if got := APIBase(in); got != want {
			t.Errorf("%s: %s", in, got)
		}
	}
}
