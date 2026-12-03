package ghapi

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/cli/go-gh/v2/pkg/api"
)

// CachedGetter performs conditional GETs within one TUI session only. It never
// persists response data, credentials or signed download URLs to disk.
type CachedGetter struct {
	Base   string
	Client *http.Client
	mu     sync.Mutex
	items  map[string]cacheEntry
}
type cacheEntry struct {
	etag string
	body []byte
}

func NewCached(host string) (*CachedGetter, error) {
	c, err := api.NewHTTPClient(api.ClientOptions{Host: host})
	if err != nil {
		return nil, err
	}
	c.Timeout = 15 * time.Second
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &CachedGetter{Base: APIBase(host), Client: c, items: map[string]cacheEntry{}}, nil
}
func (c *CachedGetter) Get(path string, v interface{}) error {
	if strings.HasPrefix(path, "/") || strings.Contains(path, "://") {
		return fmt.Errorf("invalid API path")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	e, exists := c.items[path]
	req, err := http.NewRequest(http.MethodGet, c.Base+path, nil)
	if err != nil {
		return fmt.Errorf("invalid API path")
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	if exists && e.etag != "" {
		req.Header.Set("If-None-Match", e.etag)
	}
	r, err := c.Client.Do(req)
	if err != nil {
		return &Error{Kind: KindNetwork, Path: path, Hint: "network error talking to GitHub"}
	}
	defer r.Body.Close()
	if r.StatusCode == http.StatusNotModified {
		if !exists {
			return fmt.Errorf("304 without cached response")
		}
		return json.Unmarshal(e.body, v)
	}
	if r.StatusCode != http.StatusOK {
		return classify(r, path)
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 8<<20+1))
	if err != nil {
		return fmt.Errorf("read response for %s: %w", path, err)
	}
	if len(body) > 8<<20 {
		return fmt.Errorf("response for %s exceeds 8 MiB", path)
	}
	if err = json.Unmarshal(body, v); err != nil {
		return fmt.Errorf("invalid JSON for %s: %w", path, err)
	}
	etag := r.Header.Get("ETag")
	if etag != "" {
		c.items[path] = cacheEntry{etag: etag, body: body}
	} else {
		delete(c.items, path)
	}
	return nil
}
