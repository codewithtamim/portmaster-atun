//go:build android

package network

import (
	"strconv"
	"sync"
	"time"

	"github.com/safing/portmaster/service/network/packet"
)

const repeatedBlockWindow = 2 * time.Second

var (
	recentBlocksLock  sync.Mutex
	recentBlocks      = make(map[string]time.Time)
	recentBlocksSwept time.Time
)

// isRefused returns whether the TUN stack closed the flow as soon as it was blocked.
func isRefused(conn *Connection) bool {
	if conn.Type != IPConnection || conn.Inbound {
		return false
	}
	switch conn.IPProtocol { //nolint:exhaustive
	case packet.TCP, packet.UDP:
	default:
		return false
	}
	switch conn.Verdict { //nolint:exhaustive
	case VerdictBlock, VerdictDrop, VerdictFailed:
		return true
	default:
		return false
	}
}

// endRefused avoids a separate update for the end, which a full netquery feed may drop.
func endRefused(conn *Connection) {
	if conn.Ended == 0 && isRefused(conn) {
		conn.Ended = time.Now().Unix()
		// The cleaner only does this for connections that it ends itself.
		conn.StopFirewallHandler()
	}
}

// skipRepeatedBlock returns whether the app was just refused the same destination,
// as saving every retry would stall netquery. DNS lookups are always recorded.
func skipRepeatedBlock(conn *Connection) bool {
	if !isRefused(conn) || conn.Entity == nil || conn.Entity.Port == 53 {
		return false
	}

	key := conn.ProcessContext.Source + "/" + conn.ProcessContext.Profile + "|" +
		strconv.Itoa(int(conn.IPProtocol)) + "|" + conn.Entity.IP.String() + "|" +
		strconv.Itoa(int(conn.Entity.Port))
	now := time.Now()

	recentBlocksLock.Lock()
	defer recentBlocksLock.Unlock()

	if now.Sub(recentBlocksSwept) > 10*repeatedBlockWindow {
		for k, at := range recentBlocks {
			if now.Sub(at) > repeatedBlockWindow {
				delete(recentBlocks, k)
			}
		}
		recentBlocksSwept = now
	}

	if at, ok := recentBlocks[key]; ok && now.Sub(at) < repeatedBlockWindow {
		return true
	}
	recentBlocks[key] = now
	return false
}
