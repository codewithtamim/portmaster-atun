//go:build android

package atun

import (
	"errors"
	"net"
	"testing"

	pmpacket "github.com/safing/portmaster/service/network/packet"
)

func newTestFlowTable() *flowTable {
	t := &flowTable{}
	t.resetLocked()
	return t
}

func dnsInfo(protocol pmpacket.IPProtocol, srcPort uint16) pmpacket.Info {
	return pmpacket.Info{
		Version:  pmpacket.IPv4,
		Protocol: protocol,
		Src:      net.IPv4(10, 0, 0, 2),
		SrcPort:  srcPort,
		Dst:      net.IPv4(1, 1, 1, 1),
		DstPort:  dnsPort,
	}
}

// withFlowTable swaps the global table, as flow.close releases through it.
func withFlowTable(t *testing.T) *flowTable {
	t.Helper()
	saved := flows
	flows = newTestFlowTable()
	t.Cleanup(func() { flows = saved })
	return flows
}

func TestDNSFlowPerUIDLimitAndRelease(t *testing.T) {
	for _, protocol := range []pmpacket.IPProtocol{pmpacket.TCP, pmpacket.UDP} {
		table := withFlowTable(t)
		limit := dnsFlowLimits[protocol].perUID
		const uid = 2000

		open := make([]*flow, 0, limit)
		for i := range limit {
			f, err := table.begin(dnsInfo(protocol, uint16(10000+i)))
			if err != nil {
				t.Fatalf("%s: begin %d: %s", protocol, i, err)
			}
			if !table.chargeDNS(f, uid) {
				t.Fatalf("%s: flow %d refused below the per-uid limit %d", protocol, i, limit)
			}
			open = append(open, f)
		}

		over, err := table.begin(dnsInfo(protocol, 9000))
		if err != nil {
			t.Fatalf("%s: begin over limit: %s", protocol, err)
		}
		if table.chargeDNS(over, uid) {
			t.Fatalf("%s: flow above the per-uid limit %d was allowed", protocol, limit)
		}
		// Another app is not affected.
		other, err := table.begin(dnsInfo(protocol, 9001))
		if err != nil {
			t.Fatalf("%s: begin other uid: %s", protocol, err)
		}
		if !table.chargeDNS(other, uid+1) {
			t.Fatalf("%s: other uid was refused", protocol)
		}
		over.close()
		other.close()

		// Ending a flow frees its slot.
		open[0].close()
		again, err := table.begin(dnsInfo(protocol, 9002))
		if err != nil {
			t.Fatalf("%s: begin after release: %s", protocol, err)
		}
		if !table.chargeDNS(again, uid) {
			t.Fatalf("%s: slot was not released when the flow ended", protocol)
		}
		again.close()

		for _, f := range open[1:] {
			f.close()
		}
		if table.dnsTotal[protocol] != 0 || table.dnsByUID[uidKey{protocol: protocol, uid: uid}] != 0 {
			t.Fatalf("%s: counts not released: total %d, uid %d", protocol,
				table.dnsTotal[protocol], table.dnsByUID[uidKey{protocol: protocol, uid: uid}])
		}
	}
}

func TestDNSFlowTotalLimit(t *testing.T) {
	for _, protocol := range []pmpacket.IPProtocol{pmpacket.TCP, pmpacket.UDP} {
		table := withFlowTable(t)
		limit := dnsFlowLimits[protocol].total
		perUID := dnsFlowLimits[protocol].perUID

		open := make([]*flow, 0, limit)
		for i := range limit {
			f, err := table.begin(dnsInfo(protocol, uint16(10000+i)))
			if err != nil {
				t.Fatalf("%s: begin %d: %s", protocol, i, err)
			}
			if !table.chargeDNS(f, 10000+i/perUID) {
				t.Fatalf("%s: flow %d refused below the total limit %d", protocol, i, limit)
			}
			open = append(open, f)
		}

		over, err := table.begin(dnsInfo(protocol, 9000))
		switch protocol {
		case pmpacket.UDP:
			// UDP holds an endpoint before the verdict, so the total applies at once.
			if !errors.Is(err, errDNSFlowLimit) {
				t.Fatalf("udp: begin above the total limit: got %v, want %v", err, errDNSFlowLimit)
			}
		default:
			if err != nil {
				t.Fatalf("%s: begin over limit: %s", protocol, err)
			}
			if table.chargeDNS(over, 99999) {
				t.Fatalf("%s: flow above the total limit %d was allowed", protocol, limit)
			}
			over.close()
		}

		open[0].close()
		again, err := table.begin(dnsInfo(protocol, 9001))
		if err != nil {
			t.Fatalf("%s: begin after release: %s", protocol, err)
		}
		if !table.chargeDNS(again, 99999) {
			t.Fatalf("%s: total slot was not released", protocol)
		}
		again.close()
		for _, f := range open[1:] {
			f.close()
		}
		if table.dnsTotal[protocol] != 0 {
			t.Fatalf("%s: total not released: %d", protocol, table.dnsTotal[protocol])
		}
	}
}

// DNS has its own limits, so a flood of other UDP flows does not break DNS and vice versa.
func TestDNSFlowLimitsAreSeparate(t *testing.T) {
	table := withFlowTable(t)
	limit := flowLimits[pmpacket.UDP].total

	for i := range limit {
		info := dnsInfo(pmpacket.UDP, uint16(10000+i))
		info.DstPort = 443
		if _, err := table.begin(info); err != nil {
			t.Fatalf("begin udp %d: %s", i, err)
		}
	}
	info := dnsInfo(pmpacket.UDP, 9000)
	info.DstPort = 443
	if _, err := table.begin(info); !errors.Is(err, errFlowLimit) {
		t.Fatalf("udp above limit: got %v, want %v", err, errFlowLimit)
	}

	f, err := table.begin(dnsInfo(pmpacket.UDP, 9001))
	if err != nil {
		t.Fatalf("dns flow refused while other udp is at its limit: %s", err)
	}
	if !table.chargeDNS(f, 2000) {
		t.Fatal("dns flow charge refused while other udp is at its limit")
	}
	if table.total[pmpacket.UDP] != limit {
		t.Fatalf("dns flow counted against the udp limit: %d", table.total[pmpacket.UDP])
	}
}
