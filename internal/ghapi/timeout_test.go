package ghapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDownloadDeadline(t *testing.T) {
	for _, phase := range []string{"api", "signed_headers", "signed_body", "direct_body"} {
		t.Run(phase, func(t *testing.T) {
			stall := func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(phase, "body") {
					w.Write([]byte("partial error evidence"))
					w.(http.Flusher).Flush()
				}
				<-r.Context().Done()
			}
			storage := httptest.NewServer(http.HandlerFunc(stall))
			defer storage.Close()
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if phase == "api" || phase == "direct_body" {
					stall(w, r)
					return
				}
				http.Redirect(w, r, storage.URL+"/signed?sig=SECRETSIG", 302)
			}))
			defer srv.Close()
			raw := &Raw{Base: srv.URL + "/", Authed: &http.Client{}, Anon: &http.Client{}, Timeout: 80 * time.Millisecond}
			start := time.Now()
			body, err := raw.Download("repos/o/r/actions/jobs/1/logs")
			if KindOf(err) != KindTimeout || len(body) != 0 {
				t.Fatalf("body=%q err=%v", body, err)
			}
			if time.Since(start) > time.Second {
				t.Fatal("deadline did not bound response")
			}
			if strings.Contains(err.Error(), "SECRETSIG") {
				t.Fatal("signed URL leak")
			}
		})
	}
}
