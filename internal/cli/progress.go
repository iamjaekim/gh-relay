package cli

import (
	"fmt"
	"io"
	"time"
)

// Progress is terminal-stderr only. Stdout remains one complete JSON/text result.
func startProgress(w io.Writer, enabled bool, interval time.Duration) func() {
	if !enabled {
		return func() {}
	}
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				fmt.Fprintln(w, "relay: still fetching CI evidence and context (requests are time-limited)...")
			}
		}
	}()
	return func() { close(stop); <-done }
}
