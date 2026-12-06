//go:build android

package wireguard

import (
	"testing"
	"time"
)

func TestSettleWakesCoalescesABurst(t *testing.T) {
	t.Parallel()

	wake := make(chan struct{}, 1)
	done := make(chan struct{})
	start := time.Now()

	go func() {
		for i := 0; i < 4; i++ {
			time.Sleep(40 * time.Millisecond)
			select {
			case wake <- struct{}{}:
			default:
			}
		}
	}()

	if !settleWakes(done, wake, 100*time.Millisecond, 2*time.Second) {
		t.Fatal("settleWakes reported a stop")
	}
	// Four wakes 40 ms apart must be waited out, not answered one by one.
	if elapsed := time.Since(start); elapsed < 250*time.Millisecond {
		t.Fatalf("settled after %s, want it to wait for the whole burst", elapsed)
	}
}

func TestSettleWakesGivesUpAtTheLimit(t *testing.T) {
	t.Parallel()

	wake := make(chan struct{}, 1)
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		for {
			select {
			case <-stop:
				return
			case <-time.After(10 * time.Millisecond):
				select {
				case wake <- struct{}{}:
				default:
				}
			}
		}
	}()

	start := time.Now()
	if !settleWakes(make(chan struct{}), wake, 200*time.Millisecond, 300*time.Millisecond) {
		t.Fatal("settleWakes reported a stop")
	}
	if elapsed := time.Since(start); elapsed > 600*time.Millisecond {
		t.Fatalf("settled after %s, want it capped near the limit", elapsed)
	}
}

func TestSettleWakesStopsWhenDone(t *testing.T) {
	t.Parallel()

	done := make(chan struct{})
	close(done)
	if settleWakes(done, make(chan struct{}, 1), time.Second, time.Second) {
		t.Fatal("settleWakes ignored a closed done channel")
	}
}
