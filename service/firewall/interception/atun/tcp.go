//go:build android

package atun

import (
	"net"
	"sync/atomic"
	"time"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/transport/tcp"
	"gvisor.dev/gvisor/pkg/waiter"

	"github.com/safing/portmaster/base/log"
	pmpacket "github.com/safing/portmaster/service/network/packet"
)

const (
	tcpReceiveWindow = 0 // Use the default of the stack.

	// tcpMaxInFlight must be higher than the TCP flow limit, so slow connects alone cannot reach it.
	tcpMaxInFlight = 2 << 10

	// Probes are rare, as each one wakes up the device.
	tcpKeepaliveCount    = 9
	tcpKeepaliveIdle     = 10 * time.Minute
	tcpKeepaliveInterval = 75 * time.Second
)

func newTCPForwarder(s *stackSession) *tcp.Forwarder {
	return tcp.NewForwarder(s.stack, tcpReceiveWindow, tcpMaxInFlight, func(r *tcp.ForwarderRequest) {
		// Use a worker, as Close cannot wait for the goroutine of the forwarder.
		if !s.runWorker("atun TCP flow", func() { handleTCPFlow(s, r) }) {
			// Do not refuse it, or apps retry at once and keep the closing stack busy.
			r.Complete(false)
		}
	})
}

func handleTCPFlow(s *stackSession, r *tcp.ForwarderRequest) {
	info := newPacketInfo(r.ID(), pmpacket.TCP)
	q := s.queueFor(info.Version == pmpacket.IPv6)
	if q == nil {
		r.Complete(true)
		return
	}

	f, err := flows.begin(info)
	if err != nil {
		// Ignore the SYN, as the flow is already being handled.
		r.Complete(false)
		return
	}
	handedOff := false
	defer func() {
		if !handedOff {
			f.close()
		}
	}()

	mark, uid := q.decide(f)
	switch {
	case shouldHandleDNS(s, info, mark):
		if !flows.chargeDNS(f, uid) {
			dnsFlowLimitLog.Do(func() {
				log.Warningf("atun: tcp dns flow limit reached for uid %d, refusing %s", uid, dstAddr(info))
			})
			r.Complete(true)
			return
		}
		if appConn, ok := acceptTCP(f, r); ok {
			handleDNSFlow(s, f, appConn)
		}

	case markIsBlock(mark):
		r.Complete(true)

	case !markIsForward(mark):
		r.Complete(false)

	case !flows.charge(f, uid):
		flowLimitLog.Do(func() {
			log.Warningf("atun: tcp flow limit reached for uid %d, refusing %s", uid, dstAddr(info))
		})
		r.Complete(true)

	case mark == MarkRerouteSPN:
		if appConn, ok := acceptTCP(f, r); ok {
			handedOff = handOffToSPN(f, appConn)
		}

	default:
		proxyTCP(s, f, r, mark)
	}
}

func acceptTCP(f *flow, r *tcp.ForwarderRequest) (net.Conn, bool) {
	var wq waiter.Queue
	ep, err := r.CreateEndpoint(&wq)
	if err != nil {
		r.Complete(true)
		return nil, false
	}
	// Complete now, as the request counts against tcpMaxInFlight until then.
	r.Complete(false)

	idle := tcpip.KeepaliveIdleOption(tcpKeepaliveIdle)
	_ = ep.SetSockOpt(&idle)
	interval := tcpip.KeepaliveIntervalOption(tcpKeepaliveInterval)
	_ = ep.SetSockOpt(&interval)
	_ = ep.SetSockOptInt(tcpip.KeepaliveCountOption, tcpKeepaliveCount)
	ep.SocketOptions().SetKeepAlive(true)

	appConn := gonet.NewTCPConn(&wq, ep)
	return appConn, f.addCloser(appConn)
}

// proxyTCP dials before accepting, as the app must see a failed connect to try the next address.
func proxyTCP(s *stackSession, f *flow, r *tcp.ForwarderRequest, mark int) {
	upstream, err := dialForMark(s.ctx, f.info, mark)
	if err != nil {
		log.Tracef("atun: failed to connect %s: %s", f.id, err)
		r.Complete(true)
		return
	}
	if !f.addCloser(upstream) {
		r.Complete(true)
		return
	}
	appConn, ok := acceptTCP(f, r)
	if !ok {
		return
	}

	var halfClosed atomic.Bool
	proxy(s, &flowConn{Conn: appConn, flow: f}, upstream, func(dst, src net.Conn) {
		pipeTCP(dst, src, &halfClosed)
	})
}
