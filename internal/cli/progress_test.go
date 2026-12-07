package cli

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestProgressDoesNotWriteWhenNoninteractive(t *testing.T) {
	var b bytes.Buffer
	stop := startProgress(&b, false, time.Millisecond)
	time.Sleep(5 * time.Millisecond)
	stop()
	if b.Len() != 0 {
		t.Fatal(b.String())
	}
}
func TestProgressStopsBeforeCallerReturns(t *testing.T) {
	var b bytes.Buffer
	stop := startProgress(&b, true, time.Millisecond)
	time.Sleep(20 * time.Millisecond)
	stop()
	before := b.String()
	if !strings.Contains(before, "time-limited") {
		t.Fatal(before)
	}
	time.Sleep(5 * time.Millisecond)
	if b.String() != before {
		t.Fatal("progress continued after completion")
	}
}
