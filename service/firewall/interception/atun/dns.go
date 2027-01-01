//go:build android

package atun

import (
	"errors"
	"fmt"
	"net"
	"syscall"
	"time"

	"github.com/miekg/dns"

	"github.com/safing/portmaster/base/log"
	"github.com/safing/portmaster/service/nameserver/nsutil"
	"github.com/safing/portmaster/service/network"
	pmpacket "github.com/safing/portmaster/service/network/packet"
)

const (
	dnsPort = 53

	dnsIdleTimeout = 30 * time.Second

	dnsReplyTimeout = time.Second

	// Some resolvers send the A and AAAA queries on one socket.
	dnsLingerTimeout = time.Second

	dnsQueryBufferSize = 4096
)

func isDNSPort(info pmpacket.Info) bool {
	return info.DstPort == dnsPort
}

// shouldHandleDNS must be checked before a block, as the nameserver decides on queries itself.
func shouldHandleDNS(s *stackSession, info pmpacket.Info, mark int) bool {
	return isDNSPort(info) && (mark == MarkRerouteNS || info.Dst.Equal(s.fakeDNS))
}

func handleDNSFlow(s *stackSession, f *flow, appConn net.Conn) {
	upstream, err := dialNameserver(s, f)
	if err != nil {
		log.Warningf("atun: answering dns flow %s with SERVFAIL: %s", f.id, err)
		replyServFail(dnsConn(f, appConn))
		return
	}
	relayDNS(f, dnsConn(f, &flowConn{Conn: appConn, flow: f}), upstream)
}

func dnsConn(f *flow, c net.Conn) net.Conn {
	if f.info.Protocol == pmpacket.TCP {
		return &dns.Conn{Conn: c} // Handles the length prefix.
	}
	return c
}

// dialNameserver connects to the nameserver and lets it find the app behind the queries.
func dialNameserver(s *stackSession, f *flow) (*net.UDPConn, error) {
	if f.mark.Load() == 0 {
		return nil, errors.New("no verdict")
	}
	conn, ok := network.GetConnection(f.id)
	if !ok {
		return nil, errors.New("no connection found")
	}

	c, err := dialer.DialContext(s.ctx, "udp", nsutil.BoundAddress())
	if err != nil {
		return nil, fmt.Errorf("failed to dial nameserver: %w", err)
	}
	f.addCloser(c)
	upstream, ok := c.(*net.UDPConn)
	if !ok {
		return nil, errors.New("no UDP connection")
	}

	local, ok := upstream.LocalAddr().(*net.UDPAddr)
	if !ok {
		return nil, errors.New("no local UDP address")
	}
	// The nameserver looks up the connection by source only.
	pkt := pmpacket.NewInfoPacket(pmpacket.Info{
		Protocol: pmpacket.UDP,
		Src:      local.IP,
		SrcPort:  uint16(local.Port),
	})
	pkt.SetCtx(s.ctx)
	network.SaveDNSRequestConnection(conn, pkt)

	return upstream, nil
}

func relayDNS(f *flow, appConn net.Conn, upstream *net.UDPConn) {
	raw, err := upstream.SyscallConn()
	if err != nil {
		return
	}
	isUDP := f.info.Protocol == pmpacket.UDP

	// Keep this buffer small, as apps may open thousands of DNS flows.
	query := make([]byte, dnsQueryBufferSize)
	if !isUDP {
		query = make([]byte, dns.MaxMsgSize)
	}

	timeout := dnsIdleTimeout
	for {
		_ = appConn.SetReadDeadline(time.Now().Add(timeout))
		n, err := appConn.Read(query)
		// A query that fills the buffer may be cut off.
		if err != nil || n == 0 || n == len(query) {
			return
		}
		if err = forwardQuery(appConn, upstream, raw, query[:n], isUDP); err != nil {
			log.Tracef("atun: dns %s: %s", dstAddr(f.info), err)
			return
		}
		if isUDP {
			timeout = dnsLingerTimeout
		}
	}
}

func forwardQuery(appConn, upstream net.Conn, raw syscall.RawConn, query []byte, isUDP bool) error {
	_ = upstream.SetDeadline(time.Now().Add(dnsIdleTimeout))
	if _, err := upstream.Write(query); err != nil {
		return err
	}
	// The nameserver does not answer all malformed queries.
	bp, n, err := readFromSocket(raw)
	if err != nil {
		return err
	}
	defer udpBufPool.Put(bp)
	reply := (*bp)[:n]
	if isUDP {
		reply = fitUDPReply(query, reply)
	}

	_ = appConn.SetWriteDeadline(time.Now().Add(dnsReplyTimeout))
	_, err = appConn.Write(reply)
	return err
}

// fitUDPReply truncates the reply, as the nameserver cannot tell UDP and TCP queries apart.
func fitUDPReply(query, reply []byte) []byte {
	if len(reply) <= dns.MinMsgSize {
		return reply
	}
	var q dns.Msg
	if err := q.Unpack(query); err != nil {
		return reply
	}
	size := dns.MinMsgSize
	if opt := q.IsEdns0(); opt != nil && int(opt.UDPSize()) > size {
		size = int(opt.UDPSize())
	}
	if len(reply) <= size {
		return reply
	}
	var r dns.Msg
	if err := r.Unpack(reply); err != nil {
		return reply
	}
	r.Truncate(size)
	packed, err := r.Pack()
	if err != nil {
		return reply
	}

	return packed
}

func replyServFail(appConn net.Conn) {
	buf := make([]byte, dnsQueryBufferSize)
	_ = appConn.SetDeadline(time.Now().Add(dnsReplyTimeout))
	n, err := appConn.Read(buf)
	if err != nil {
		return
	}

	var query, reply dns.Msg
	if err := query.Unpack(buf[:n]); err != nil {
		return
	}
	if packed, err := reply.SetRcode(&query, dns.RcodeServerFailure).Pack(); err == nil {
		_, _ = appConn.Write(packed)
	}
}
