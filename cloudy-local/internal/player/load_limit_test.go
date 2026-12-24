package player

import (
	"context"
	"testing"
)

// A timed-out selection leaves loading after the configured number of retries.
func TestRC2RetryLimit(t *testing.T) {
	p := &Player{MaxLoadRetries: 2, retries: 2, playing: true}
	if p.retryLoad(0, 1, context.DeadlineExceeded) || p.loading || p.retryTimer != nil {
		t.Fatal("kept buffering after retry limit")
	}
}
