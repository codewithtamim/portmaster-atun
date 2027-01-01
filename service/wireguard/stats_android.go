//go:build android

package wireguard

import (
	"strconv"
	"strings"
	"time"
)

// Stats holds the device counters, summed up over all peers.
type Stats struct {
	RxBytes       uint64
	TxBytes       uint64
	LastHandshake time.Time
}

// parseStats parses the output of device.IpcGet. Never log it, as it includes the private key.
func parseStats(uapi string) Stats {
	var stats Stats
	var handshakeSec, handshakeNsec int64
	var newest bool

	for line := range strings.SplitSeq(uapi, "\n") {
		key, value, found := strings.Cut(strings.TrimSpace(line), "=")
		if !found {
			continue
		}

		switch key {
		case "rx_bytes":
			stats.RxBytes += parseUint(value)
		case "tx_bytes":
			stats.TxBytes += parseUint(value)
		case "last_handshake_time_sec":
			sec := parseInt(value)
			newest = sec > handshakeSec
			if newest {
				handshakeSec, handshakeNsec = sec, 0
			}
		case "last_handshake_time_nsec":
			if newest {
				handshakeNsec = parseInt(value)
			}
		}
	}

	if handshakeSec > 0 {
		stats.LastHandshake = time.Unix(handshakeSec, handshakeNsec)
	}

	return stats
}

func parseUint(s string) uint64 {
	v, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		return 0
	}
	return v
}

func parseInt(s string) int64 {
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0
	}
	return v
}
