package ghapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestConditionalGet(t *testing.T) {
	n := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n++
		if n == 2 {
			if r.Header.Get("If-None-Match") != `"v1"` {
				t.Error("missing etag")
			}
			w.WriteHeader(304)
			return
		}
		w.Header().Set("ETag", `"v1"`)
		w.Write([]byte(`{"value":42}`))
	}))
	defer s.Close()
	c := &CachedGetter{Base: s.URL + "/", Client: s.Client(), items: map[string]cacheEntry{}}
	for i := 0; i < 2; i++ {
		var v map[string]json.Number
		if err := c.Get("x", &v); err != nil || v["value"] != "42" {
			t.Fatal(v, err)
		}
	}
	if n != 2 {
		t.Fatal(n)
	}
}
func TestFailedResponseDoesNotUseStaleCache(t *testing.T) {
	n := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n++
		if n > 1 {
			w.WriteHeader(403)
			return
		}
		w.Header().Set("ETag", `"v1"`)
		w.Write([]byte(`{"value":1}`))
	}))
	defer s.Close()
	c := &CachedGetter{Base: s.URL + "/", Client: s.Client(), items: map[string]cacheEntry{}}
	var v map[string]int
	if err := c.Get("x", &v); err != nil {
		t.Fatal(err)
	}
	if err := c.Get("x", &v); err == nil {
		t.Fatal("silently used stale state")
	}
}
