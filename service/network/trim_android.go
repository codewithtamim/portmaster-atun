//go:build android

package network

import (
	"cmp"
	"runtime"
	"slices"
	"time"

	"github.com/safing/portmaster/service/mgr"
)

const (
	maxEndedConnsKept = 2000

	// Connections may still be looked up right after they ended.
	trimMinEndedAge    = 10 * time.Second
	trimMinEndedAgeDNS = 3 * time.Second

	// Without a forced collection, it may take minutes to free the memory after a flood.
	collectAfterTrimming = 1000
)

// Apps still create connections while the screen is off.
const cleanerSleepTickDuration = time.Minute

type endedConn struct {
	conn *Connection
	at   int64
}

func trimEndedConnections(now time.Time) {
	dropped := trimEndedIn(conns, now.Add(-trimMinEndedAge).Unix()) +
		trimEndedIn(dnsConns, now.Add(-trimMinEndedAgeDNS).Unix())
	if dropped >= collectAfterTrimming {
		module.mgr.Go("collect trimmed connections", func(*mgr.WorkerCtx) error {
			runtime.GC()
			return nil
		})
	}
}

func trimEndedIn(cs *connectionStore, endedBefore int64) (dropped int) {
	if cs.len() <= maxEndedConnsKept {
		return 0
	}
	ended := make([]endedConn, 0, cs.len())
	for _, conn := range cs.list() {
		conn.Lock()
		at := conn.Ended
		conn.Unlock()
		if at != 0 && at < endedBefore {
			ended = append(ended, endedConn{conn, at})
		}
	}
	if len(ended) <= maxEndedConnsKept {
		return 0
	}

	slices.SortFunc(ended, func(a, b endedConn) int { return cmp.Compare(a.at, b.at) })
	for _, e := range ended[:len(ended)-maxEndedConnsKept] {
		e.conn.Lock()
		// Check if the connection was reopened or forgotten in the meantime.
		if e.conn.Ended == e.at && !e.conn.Meta().IsDeleted() {
			// Do not push an update, as netquery would save the connection again.
			cs.delete(e.conn)
			e.conn.Meta().Delete()
			dropped++
		}
		e.conn.Unlock()
	}
	return dropped
}
