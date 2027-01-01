//go:build android

package atun

import (
	"fmt"
	"net"
	"strconv"
	"time"

	"github.com/tevino/abool"
	"gvisor.dev/gvisor/pkg/tcpip/stack"

	pmpacket "github.com/safing/portmaster/service/network/packet"
	"github.com/safing/portmaster/service/process"
)

// Same values as in nfq.
const (
	MarkAccept           = 1700
	MarkBlock            = 1701
	MarkDrop             = 1702
	MarkAcceptFinal      = 1709
	MarkAcceptAlways     = 1710
	MarkBlockAlways      = 1711
	MarkDropAlways       = 1712
	MarkRerouteNS        = 1799
	MarkRerouteSPN       = 1717
	MarkRerouteSplitTun  = 1719
	MarkRerouteWireGuard = 1720
)

func markToString(mark int) string {
	switch mark {
	case MarkAccept:
		return "Accept"
	case MarkBlock:
		return "Block"
	case MarkDrop:
		return "Drop"
	case MarkAcceptFinal:
		return "AcceptFinal"
	case MarkAcceptAlways:
		return "AcceptAlways"
	case MarkBlockAlways:
		return "BlockAlways"
	case MarkDropAlways:
		return "DropAlways"
	case MarkRerouteNS:
		return "RerouteNS"
	case MarkRerouteSPN:
		return "RerouteSPN"
	case MarkRerouteSplitTun:
		return "RerouteSplitTun"
	case MarkRerouteWireGuard:
		return "RerouteWireGuard"
	}
	return "unknown"
}

// packet stands for a whole flow, as the firewall decides once per flow.
type packet struct {
	pmpacket.Base

	pktID          uint32
	queue          *Queue
	verdictSet     chan struct{}
	verdictPending *abool.AtomicBool
	verdict        int // Set before verdictSet is closed.
}

func (pkt *packet) ID() string {
	return fmt.Sprintf("atun-pkt:%d qid:%d", pkt.pktID, pkt.queue.id)
}

// LoadPacketData does nothing, as there is no payload to load.
func (pkt *packet) LoadPacketData() error {
	return nil
}

// VerdictSet returns whether a verdict was already applied, e.g. the drop after the verdict timeout.
func (pkt *packet) VerdictSet() bool {
	return pkt.verdictPending.IsSet()
}

func (pkt *packet) mark(mark int) error {
	if !pkt.verdictPending.SetToIf(false, true) {
		return ErrVerdictAlreadySet
	}

	pkt.verdict = mark
	close(pkt.verdictSet)
	return nil
}

func (pkt *packet) Accept() error {
	return pkt.mark(MarkAccept)
}

func (pkt *packet) Block() error {
	return pkt.mark(MarkBlock)
}

func (pkt *packet) Drop() error {
	return pkt.mark(MarkDrop)
}

func (pkt *packet) PermanentAccept() error {
	return pkt.mark(MarkAcceptAlways)
}

func (pkt *packet) PermanentAcceptFinal() error {
	return pkt.mark(MarkAcceptFinal)
}

func (pkt *packet) PermanentBlock() error {
	return pkt.mark(MarkBlockAlways)
}

func (pkt *packet) PermanentDrop() error {
	return pkt.mark(MarkDropAlways)
}

func (pkt *packet) RerouteToNameserver() error {
	return pkt.mark(MarkRerouteNS)
}

func (pkt *packet) RerouteToTunnel() error {
	return pkt.mark(MarkRerouteSPN)
}

func (pkt *packet) RerouteToWireGuard() error {
	return pkt.mark(MarkRerouteWireGuard)
}

func (pkt *packet) RerouteToSplitTun() error {
	return pkt.mark(MarkRerouteSplitTun)
}

var _ pmpacket.Packet = &packet{}

// newPacketInfo swaps the addresses, as the app is the remote side for the stack.
func newPacketInfo(id stack.TransportEndpointID, protocol pmpacket.IPProtocol) pmpacket.Info {
	appIP := net.IP(id.RemoteAddress.AsSlice())
	dstIP := net.IP(id.LocalAddress.AsSlice())

	version := pmpacket.IPv6
	if appIP.To4() != nil {
		version = pmpacket.IPv4
	}

	return pmpacket.Info{
		Inbound:  false,
		Version:  version,
		Protocol: protocol,
		Src:      appIP,
		SrcPort:  id.RemotePort,
		Dst:      dstIP,
		DstPort:  id.LocalPort,
		PID:      process.UndefinedProcessID,
		SeenAt:   time.Now(),
	}
}

func dstAddr(info pmpacket.Info) string {
	return net.JoinHostPort(info.Dst.String(), strconv.Itoa(int(info.DstPort)))
}
