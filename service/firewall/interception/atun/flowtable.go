//go:build android

package atun

import (
	"errors"
	"slices"
	"sync"
	"time"

	"golang.org/x/time/rate"

	"github.com/safing/portmaster/base/log"
	"github.com/safing/portmaster/service/network"
	pmpacket "github.com/safing/portmaster/service/network/packet"
)

// flows replaces conntrack: closing a flow makes the app connect again and get a new verdict.
var flows = &flowTable{}

type flowTable struct {
	mu    sync.RWMutex
	flows map[string]*flow
	// retired holds closed flows by ID, oldest first, until their final byte totals are reported.
	retired map[string][]*flow

	total map[pmpacket.IPProtocol]int
	byUID map[uidKey]int

	dnsTotal map[pmpacket.IPProtocol]int
	dnsByUID map[uidKey]int
}

type uidKey struct {
	protocol pmpacket.IPProtocol
	uid      int
}

var (
	errFlowExists = errors.New("flow already tracked")
	errFlowLimit  = errors.New("flow limit reached")
	// errDNSFlowLimit is for flows to port 53, which are answered by the nameserver.
	errDNSFlowLimit = errors.New("dns flow limit reached")
)

// flowLimits keeps a single app from using up all buffers and sockets.
var flowLimits = map[pmpacket.IPProtocol]struct{ total, perUID int }{
	pmpacket.TCP: {total: 1024, perUID: 256},
	pmpacket.UDP: {total: 1024, perUID: 128},
}

// dnsFlowLimits are separate, so that DNS keeps working when an app uses up the other limits.
// Each flow holds a nameserver socket, and TCP a large buffer. App DNS mostly arrives
// via the system resolver, so a few uids send many queries at once.
var dnsFlowLimits = map[pmpacket.IPProtocol]struct{ total, perUID int }{
	pmpacket.TCP: {total: 256, perUID: 128},
	pmpacket.UDP: {total: 1024, perUID: 512},
}

var (
	flowLimitLog    = rate.Sometimes{Interval: 10 * time.Second}
	dnsFlowLimitLog = rate.Sometimes{Interval: 10 * time.Second}
)

func (t *flowTable) resetLocked() {
	t.flows = make(map[string]*flow)
	t.retired = make(map[string][]*flow)
	t.total = make(map[pmpacket.IPProtocol]int)
	t.byUID = make(map[uidKey]int)
	t.dnsTotal = make(map[pmpacket.IPProtocol]int)
	t.dnsByUID = make(map[uidKey]int)
}

func (t *flowTable) begin(info pmpacket.Info) (*flow, error) {
	f := &flow{id: info.CreateConnectionID(), info: info}

	t.mu.Lock()
	defer t.mu.Unlock()

	if _, exists := t.flows[f.id]; exists {
		return nil, errFlowExists
	}
	// UDP flows already hold an endpoint, so count them before the verdict. DNS has its own limits.
	if info.Protocol == pmpacket.UDP {
		switch {
		case isDNSPort(info):
			if !t.countDNSLocked(f) {
				return nil, errDNSFlowLimit
			}
		case !t.countLocked(f):
			return nil, errFlowLimit
		}
	}
	t.flows[f.id] = f

	return f, nil
}

// charge counts a decided flow against the limits and returns whether it may continue.
func (t *flowTable) charge(f *flow, uid int) bool {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.flows[f.id] != f || !t.countLocked(f) {
		return false
	}
	if uid < 0 {
		return true
	}

	key := uidKey{protocol: f.info.Protocol, uid: uid}
	if t.byUID[key] >= flowLimits[f.info.Protocol].perUID {
		return false
	}
	t.byUID[key]++
	f.countedUID = true
	f.uid = uid

	return true
}

// chargeDNS counts a flow that the nameserver answers against the DNS limits and returns whether it may continue.
func (t *flowTable) chargeDNS(f *flow, uid int) bool {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.flows[f.id] != f || !t.countDNSLocked(f) {
		return false
	}
	if uid < 0 || f.countedDNSUID {
		return true
	}

	key := uidKey{protocol: f.info.Protocol, uid: uid}
	if t.dnsByUID[key] >= dnsFlowLimits[f.info.Protocol].perUID {
		return false
	}
	t.dnsByUID[key]++
	f.countedDNSUID = true
	f.dnsUID = uid

	return true
}

func (t *flowTable) countDNSLocked(f *flow) bool {
	if f.countedDNSTotal {
		return true
	}
	if t.dnsTotal[f.info.Protocol] >= dnsFlowLimits[f.info.Protocol].total {
		return false
	}
	t.dnsTotal[f.info.Protocol]++
	f.countedDNSTotal = true

	return true
}

func (t *flowTable) countLocked(f *flow) bool {
	if f.countedTotal {
		return true
	}
	if t.total[f.info.Protocol] >= flowLimits[f.info.Protocol].total {
		return false
	}
	t.total[f.info.Protocol]++
	f.countedTotal = true

	return true
}

func (t *flowTable) end(f *flow) {
	t.mu.Lock()
	defer t.mu.Unlock()

	// The ID may already belong to a flow of the next session.
	if t.flows[f.id] != f {
		return
	}
	delete(t.flows, f.id)
	if f.countedTotal {
		t.total[f.info.Protocol]--
	}
	if f.countedUID {
		t.byUID[uidKey{protocol: f.info.Protocol, uid: f.uid}]--
	}
	if f.countedDNSTotal {
		t.dnsTotal[f.info.Protocol]--
	}
	if f.countedDNSUID {
		t.dnsByUID[uidKey{protocol: f.info.Protocol, uid: f.dnsUID}]--
	}
	f.retiredAt = time.Now().Unix()
	t.retired[f.id] = append(t.retired[f.id], f)
}

// takeRetired returns the last retired flow with the ID, as it continued the totals of the others.
func (t *flowTable) takeRetired(connID string) *flow {
	t.mu.Lock()
	defer t.mu.Unlock()

	retired := t.retired[connID]
	if len(retired) == 0 {
		return nil
	}
	delete(t.retired, connID)
	return retired[len(retired)-1]
}

func (t *flowTable) removeRetired(target *flow) {
	t.mu.Lock()
	defer t.mu.Unlock()

	retired := slices.DeleteFunc(t.retired[target.id], func(f *flow) bool {
		return f == target
	})
	if len(retired) == 0 {
		delete(t.retired, target.id)
		return
	}
	t.retired[target.id] = retired
}

func (t *flowTable) get(connID string) (*flow, bool) {
	t.mu.RLock()
	defer t.mu.RUnlock()

	f, ok := t.flows[connID]
	return f, ok
}

// all returns the retired flows first, as an active flow with the same ID has higher totals.
func (t *flowTable) all() []*flow {
	t.mu.RLock()
	defer t.mu.RUnlock()

	all := make([]*flow, 0, len(t.retired)+len(t.flows))
	for _, retired := range t.retired {
		all = append(all, retired...)
	}
	for _, f := range t.flows {
		all = append(all, f)
	}

	return all
}

func init() {
	network.SetFlowAlive(func(id string) bool {
		_, ok := flows.get(id)
		return ok
	})
}

// InitFlowTable resets the flow table for a new session.
func InitFlowTable() error {
	flows.mu.Lock()
	defer flows.mu.Unlock()

	flows.resetLocked()
	return nil
}

// TeardownFlowTable closes all flows.
func TeardownFlowTable() {
	flows.mu.Lock()
	open := flows.flows
	flows.resetLocked()
	flows.mu.Unlock()

	for _, f := range open {
		f.close()
	}
}

// DeleteAllMarkedConnection closes all flows that already have a verdict.
func DeleteAllMarkedConnection() error {
	var deleted int
	for _, f := range flows.all() {
		if f.mark.Load() != 0 {
			f.close()
			deleted++
		}
	}

	if deleted > 0 {
		log.Debugf("atun: deleted %d marked connections", deleted)
	}

	return nil
}

// DeleteMarkedConnection closes the flow for the given connection.
func DeleteMarkedConnection(conn *network.Connection) error {
	if conn == nil {
		return nil
	}

	if f, ok := flows.get(conn.ID); ok {
		f.close()
	}

	return nil
}
