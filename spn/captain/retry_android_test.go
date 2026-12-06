//go:build android

package captain

import (
	"testing"
	"time"
)

func TestConnectRetryDelayGrowsAndStopsAtTheCap(t *testing.T) {
	t.Parallel()

	want := []time.Duration{
		5 * time.Second,
		10 * time.Second,
		20 * time.Second,
		40 * time.Second,
		80 * time.Second,
		160 * time.Second,
		connectRetryMax,
		connectRetryMax,
	}
	for failures, expected := range want {
		if got := connectRetryDelay(failures); got != expected {
			t.Errorf("after %d failures: got %v, want %v", failures, got, expected)
		}
	}
}
