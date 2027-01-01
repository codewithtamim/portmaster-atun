//go:build android

// Package atun is the interception backend for Android.
package atun

import (
	"errors"
	"sync/atomic"
	"time"

	"github.com/tevino/abool"

	"github.com/safing/portmaster/base/log"
	"github.com/safing/portmaster/base/utils/aprotect"
	"github.com/safing/portmaster/service/mgr"
	pmpacket "github.com/safing/portmaster/service/network/packet"
)

var (
	ErrInvalidFD         = errors.New("atun: invalid TUN fd")
	ErrInvalidMTU        = errors.New("atun: invalid TUN mtu")
	ErrStackClosed       = errors.New("atun: stack closed")
	ErrNoTunConfig       = errors.New("atun: no TUN configured, StartTun has not run")
	ErrInvalidDNSAddr    = errors.New("atun: invalid fake DNS address")
	ErrInvalidTunAddr    = errors.New("atun: invalid TUN address")
	ErrVerdictAlreadySet = errors.New("atun: verdict already set")
	ErrNoProtector       = errors.New("atun: socket protector not registered")
)

const (
	packetQueueSize = 1000
	submitTimeout   = time.Second
)

var (
	nextPacketID atomic.Uint32

	// session is atomic, as the app polls Running from its main thread.
	// TODO: find a better way to do it instead of polling ?
	session atomic.Pointer[stackSession]
)

// Running reports whether a TUN session is open.
func Running() bool {
	return session.Load() != nil
}

// Open starts a session on the TUN set by SetTunConfig.
func Open(workerManager *mgr.Manager) error {
	// Without a protector, upstream connections would loop back into the TUN.
	if !aprotect.HasProtector() {
		return ErrNoProtector
	}
	if Running() {
		return nil
	}

	cfg, ok := CurrentTunConfig()
	if !ok {
		return ErrNoTunConfig
	}
	s, err := newStack(cfg, workerManager)
	if err != nil {
		return err
	}
	session.Store(s)

	return nil
}

// Close tears down the session. Destroy the queues first.
func Close() error {
	s := session.Swap(nil)
	if s == nil {
		return nil
	}

	return s.Close()
}

// Queue hands the flows of one IP family to the firewall.
type Queue struct {
	id      uint16
	stack   *stackSession
	packets chan pmpacket.Packet
	closed  atomic.Bool
}

// New opens the queue for one IP family.
func New(qid uint16, v6 bool) (*Queue, error) {
	s := session.Load()
	if s == nil {
		return nil, ErrStackClosed
	}

	q := &Queue{
		id:      qid,
		stack:   s,
		packets: make(chan pmpacket.Packet, packetQueueSize),
	}
	if v6 {
		s.queue6.Store(q)
	} else {
		s.queue4.Store(q)
	}

	return q, nil
}

// Destroy stops queueing. The channel stays open, as its reader would get nil packets.
func (q *Queue) Destroy() {
	q.closed.Store(true)
}

// PacketChannel returns the packet channel.
func (q *Queue) PacketChannel() <-chan pmpacket.Packet {
	return q.packets
}

func (q *Queue) submit(pkt *packet) bool {
	if q.closed.Load() {
		return false
	}

	select {
	case q.packets <- pkt:
		return true
	case <-q.stack.ctx.Done():
		return false
	case <-time.After(submitTimeout):
		log.Warningf("atun: failed to queue packet %s after %s, dropping", pkt, submitTimeout)
		return false
	}
}

func (q *Queue) newPacket(info pmpacket.Info) *packet {
	pkt := &packet{
		pktID:          nextPacketID.Add(1),
		queue:          q,
		verdictSet:     make(chan struct{}),
		verdictPending: abool.New(),
	}
	pkt.SetPacketInfo(info)

	return pkt
}
