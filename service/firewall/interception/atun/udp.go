//go:build android

package atun

import (
	"errors"
	"net"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
	"gvisor.dev/gvisor/pkg/tcpip/transport/udp"
	"gvisor.dev/gvisor/pkg/waiter"

	"github.com/safing/portmaster/base/log"
	pmpacket "github.com/safing/portmaster/service/network/packet"
)

// newUDPForwarder replaces udp.Forwarder, which never releases its clone of the packet.
func newUDPForwarder(s *stackSession) func(stack.TransportEndpointID, *stack.PacketBuffer) bool {
	return func(id stack.TransportEndpointID, pkt *stack.PacketBuffer) bool {
		// Create the endpoint before the verdict, so that it queues further datagrams.
		var wq waiter.Queue
		ep, err := udp.NewForwarderRequest(s.stack, id, pkt).CreateEndpoint(&wq)
		if err != nil {
			return false
		}
		// With DF set, all datagrams get the IP ID 0 and fragments of parallel replies are mixed up.
		_ = ep.SetSockOptInt(tcpip.MTUDiscoverOption, int(tcpip.PMTUDiscoveryDont))

		appConn := gonet.NewUDPConn(&wq, ep)
		if !s.runWorker("atun UDP flow", func() { handleUDPFlow(s, id, appConn) }) {
			_ = appConn.Close()
		}

		return true
	}
}

func handleUDPFlow(s *stackSession, id stack.TransportEndpointID, conn net.Conn) {
	info := newPacketInfo(id, pmpacket.UDP)
	q := s.queueFor(info.Version == pmpacket.IPv6)
	if q == nil {
		_ = conn.Close()
		return
	}

	f, err := flows.begin(info)
	if err != nil {
		limitLog := &flowLimitLog
		if errors.Is(err, errDNSFlowLimit) {
			limitLog = &dnsFlowLimitLog
		}
		limitLog.Do(func() {
			log.Warningf("atun: dropping udp flow to %s: %s", dstAddr(info), err)
		})
		_ = conn.Close()
		return
	}
	appConn := newIdleConn(f, conn)
	f.addCloser(appConn)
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
				log.Warningf("atun: udp dns flow limit reached for uid %d, dropping %s", uid, dstAddr(info))
			})
			return
		}
		handleDNSFlow(s, f, appConn)

	case markIsBlock(mark):
		rejectUDP(s, id)

	case !markIsForward(mark):
		// Drop without an answer.

	case !flows.charge(f, uid):
		flowLimitLog.Do(func() {
			log.Warningf("atun: udp flow limit reached for uid %d, dropping %s", uid, dstAddr(info))
		})

	case mark == MarkRerouteSPN:
		handedOff = handOffToSPN(f, appConn)

	default:
		proxyUDP(s, f, appConn, mark)
	}
}

func proxyUDP(s *stackSession, f *flow, appConn net.Conn, mark int) {
	upstream, err := dialForMark(s.ctx, f.info, mark)
	if err != nil {
		log.Tracef("atun: failed to connect %s: %s", f.id, err)
		return
	}
	f.addCloser(upstream)

	proxy(s, &flowConn{Conn: appConn, flow: f}, upstream, func(dst, src net.Conn) {
		copyDatagrams(dst, src)
		// There is no half-close, so end the other direction as well.
		f.close()
	})
}
