//go:build android

package atun

import (
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/safing/portmaster/base/log"
	"github.com/safing/portmaster/service/network"
	pmpacket "github.com/safing/portmaster/service/network/packet"
	"github.com/safing/portmaster/spn/crew"
)

// verdictTimeout must be longer than the firewall waits for a prompt response.
const verdictTimeout = 20 * time.Second

type flow struct {
	id   string
	info pmpacket.Info
	mark atomic.Int32

	// Byte totals as seen by the app.
	rx         atomic.Uint64
	tx         atomic.Uint64
	reportedRx atomic.Uint64
	reportedTx atomic.Uint64

	mu      sync.Mutex
	closers []io.Closer
	closed  bool

	retiredAt int64 // Unix seconds

	// Guarded by flows.mu.
	countedTotal bool
	countedUID   bool
	uid          int

	countedDNSTotal bool
	countedDNSUID   bool
	dnsUID          int
}

// addCloser closes c together with the flow. It returns false if that already happened.
func (f *flow) addCloser(c io.Closer) bool {
	f.mu.Lock()
	closed := f.closed
	if !closed {
		f.closers = append(f.closers, c)
	}
	f.mu.Unlock()

	if closed {
		_ = c.Close()
	}
	return !closed
}

func (f *flow) close() {
	f.mu.Lock()
	if f.closed {
		f.mu.Unlock()
		return
	}
	f.closed = true
	closers := f.closers
	f.closers = nil
	f.mu.Unlock()

	flows.end(f)

	for _, c := range closers {
		_ = c.Close()
	}
}

// resumeCounters continues the totals of an earlier flow with the same ID, as they must never go backwards.
func (f *flow) resumeCounters() {
	conn, ok := network.GetConnection(f.id)
	if !ok {
		return
	}
	// Take the earlier flow first, as the connection may not have its last totals yet.
	earlier := flows.takeRetired(f.id)
	conn.Lock()
	received, sent := conn.BytesReceived, conn.BytesSent
	started := conn.Started
	conn.Unlock()

	totalReceived, totalSent := received, sent
	if earlier != nil && started <= earlier.retiredAt {
		totalReceived = max(received, earlier.rx.Load())
		totalSent = max(sent, earlier.tx.Load())
	}

	// Set all counters at once, or a zero total could be reported in between.
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reportedRx.Store(received)
	f.reportedTx.Store(sent)
	f.rx.Store(totalReceived)
	f.tx.Store(totalSent)
}

// decide returns the verdict, or zero if there was none, and the uid of the app, or -1 if unknown.
func (q *Queue) decide(f *flow) (mark, uid int) {
	if !isDNSPort(f.info) && isLocalDNSHost(f.info.Dst) {
		f.mark.Store(MarkAcceptAlways)
		return MarkAcceptAlways, -1
	}

	pkt := q.newPacket(f.info)
	network.PrepareReused(pkt)
	if !q.submit(pkt) {
		return 0, -1
	}

	select {
	case <-pkt.verdictSet:
	case <-time.After(verdictTimeout):
		log.Warningf("atun: verdict for %s timed out after %s, dropping", pkt, verdictTimeout)
		// Set a verdict, so the firewall skips the packet if it is still queued.
		_ = pkt.Drop()
		return 0, -1
	case <-q.stack.ctx.Done():
		_ = pkt.Drop()
		return 0, -1
	}

	log.Tracef("atun: %s verdict %s", pkt, markToString(pkt.verdict))
	f.resumeCounters()
	mark = pkt.verdict
	if markIsForward(mark) && !markIsCurrent(f.id, mark) {
		log.Debugf("atun: verdict for %s changed in the meantime, dropping", pkt)
		mark = MarkDrop
	}
	// Set the mark last, as a reset closes all marked flows.
	f.mark.Store(int32(mark))

	uid = -1
	if pkt.Info().UID != nil {
		uid = *pkt.Info().UID
	}
	return mark, uid
}

// markIsCurrent returns whether the mark matches the verdict of the connection. The firewall
// does not lock decided connections, so it may apply the temporary accept of a re-evaluation.
// Later changes close the flow.
func markIsCurrent(connID string, mark int) bool {
	conn, ok := network.GetConnection(connID)
	if !ok {
		return false
	}
	conn.Lock()
	defer conn.Unlock()

	switch conn.Verdict { //nolint:exhaustive
	case network.VerdictAccept:
		return markIsAccept(mark)
	case network.VerdictRerouteToTunnel:
		return mark == MarkRerouteSPN
	case network.VerdictRerouteToSplitTun:
		return mark == MarkRerouteSplitTun
	case network.VerdictRerouteToWireGuard:
		return mark == MarkRerouteWireGuard
	default:
		return false
	}
}

func markIsAccept(mark int) bool {
	return mark == MarkAccept || mark == MarkAcceptAlways || mark == MarkAcceptFinal
}

func markIsBlock(mark int) bool {
	return mark == MarkBlock || mark == MarkBlockAlways
}

func markIsForward(mark int) bool {
	return markIsAccept(mark) || mark == MarkRerouteSPN || mark == MarkRerouteSplitTun || mark == MarkRerouteWireGuard
}

// handOffToSPN returns true if crew took over the connection and will close the flow.
func handOffToSPN(f *flow, appConn net.Conn) bool {
	conn, ok := network.GetConnection(f.id)
	if !ok {
		log.Warningf("atun: no connection found for tunnelled flow %s", f.id)
		return false
	}
	crew.HandleSluiceRequest(conn, &flowConn{Conn: appConn, flow: f})

	return true
}

// flowConn counts the traffic of the app. Closing it closes the flow.
type flowConn struct {
	net.Conn

	flow *flow
}

func (c *flowConn) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	c.flow.tx.Add(uint64(n))
	return n, err
}

func (c *flowConn) Write(b []byte) (int, error) {
	n, err := c.Conn.Write(b)
	c.flow.rx.Add(uint64(n))
	return n, err
}

func (c *flowConn) CloseRead() error {
	if hc, ok := c.Conn.(halfCloser); ok {
		return hc.CloseRead()
	}
	return nil
}

func (c *flowConn) CloseWrite() error {
	if hc, ok := c.Conn.(halfCloser); ok {
		return hc.CloseWrite()
	}
	return nil
}

func (c *flowConn) Close() error {
	c.flow.close()
	return nil
}

// idleConn closes the flow after udpIdleTimeout without traffic in either direction.
type idleConn struct {
	net.Conn

	timer *time.Timer
}

func newIdleConn(f *flow, c net.Conn) *idleConn {
	return &idleConn{Conn: c, timer: time.AfterFunc(udpIdleTimeout, f.close)}
}

func (c *idleConn) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	if err == nil {
		c.timer.Reset(udpIdleTimeout)
	}
	return n, err
}

func (c *idleConn) Write(b []byte) (int, error) {
	n, err := c.Conn.Write(b)
	if err == nil {
		c.timer.Reset(udpIdleTimeout)
	}
	return n, err
}

func (c *idleConn) Close() error {
	c.timer.Stop()
	return c.Conn.Close()
}
