//go:build android

package wireguard

import (
	"testing"
	"time"

	"golang.zx2c4.com/wireguard/conn/bindtest"
	"golang.zx2c4.com/wireguard/device"
	"golang.zx2c4.com/wireguard/tun/tuntest"
)

// testSession returns a session with a device that opens no sockets.
func testSession() *session {
	tun := tuntest.NewChannelTUN()
	dev := device.NewDevice(tun.TUN(), bindtest.NewChannelBinds()[0], device.NewLogger(device.LogLevelSilent, ""))
	return &session{dev: dev, startedAt: time.Now()}
}

func backoffBounds(failures int) (lo, hi time.Duration) {
	d := min(minBackoff<<min(failures-1, 8), maxBackoff)
	return d / 2, d
}

// A device that starts but never handshakes must back off further each time, as
// it otherwise rebuilds at the same pace forever.
func TestNoHandshakeRebuildsBackOff(t *testing.T) {
	t.Parallel()

	w := &WireGuard{}
	for attempt := 1; attempt <= 10; attempt++ {
		// The device comes up fine, but the peer never answers.
		w.adopt(testSession())
		w.noteHandshake(w.session, Stats{})

		delay := w.rebuildLater()
		if w.session != nil {
			t.Fatal("rebuild left the device up")
		}
		if w.failures != attempt {
			t.Fatalf("attempt %d: failures = %d, starting the device must not reset them", attempt, w.failures)
		}
		lo, hi := backoffBounds(attempt)
		if delay < lo-time.Second/10 || delay > hi {
			t.Errorf("attempt %d: delay %s, want %s to %s", attempt, delay, lo, hi)
		}
	}
	if lo, _ := backoffBounds(w.failures); lo != maxBackoff/2 {
		t.Errorf("backoff did not reach the maximum, lower bound %s", lo)
	}

	// The first try after a handshake is as quick as ever.
	s := testSession()
	w.adopt(s)
	w.noteHandshake(s, Stats{LastHandshake: time.Now()})
	if w.failures != 0 || !w.retryAt.IsZero() || !s.everHandshaked {
		t.Fatalf("handshake did not reset the backoff: failures %d, retryAt %s", w.failures, w.retryAt)
	}
	if delay := w.rebuildLater(); delay > minBackoff {
		t.Errorf("first rebuild after a handshake waits %s, want at most %s", delay, minBackoff)
	}
}

func TestBackoffSequence(t *testing.T) {
	t.Parallel()

	for failures := 1; failures <= 12; failures++ {
		lo, hi := backoffBounds(failures)
		for range 20 {
			if d := backoff(failures); d < lo || d > hi {
				t.Fatalf("backoff(%d) = %s, want %s to %s", failures, d, lo, hi)
			}
		}
	}
	if _, hi := backoffBounds(1); hi != minBackoff {
		t.Errorf("first retry is not the quickest: %s", hi)
	}
	if _, hi := backoffBounds(12); hi != maxBackoff {
		t.Errorf("backoff is not capped at %s: %s", maxBackoff, hi)
	}
}
