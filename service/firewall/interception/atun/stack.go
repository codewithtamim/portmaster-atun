//go:build android

package atun

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sys/unix"
	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/link/fdbased"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv6"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
	"gvisor.dev/gvisor/pkg/tcpip/transport/icmp"
	"gvisor.dev/gvisor/pkg/tcpip/transport/tcp"
	"gvisor.dev/gvisor/pkg/tcpip/transport/udp"

	"github.com/safing/portmaster/base/log"
	"github.com/safing/portmaster/service/mgr"
)

const tunNICID = 1

type stackSession struct {
	tunFD   int
	stack   *stack.Stack
	fakeDNS net.IP

	ctx    context.Context
	cancel context.CancelFunc
	mgr    *mgr.Manager

	queue4 atomic.Pointer[Queue]
	queue6 atomic.Pointer[Queue]

	// workersLock prevents adding workers after Close started waiting for them.
	workersLock sync.Mutex
	workers     sync.WaitGroup
}

func newStack(cfg TunConfig, workerManager *mgr.Manager) (*stackSession, error) {
	tunFD, err := unix.FcntlInt(uintptr(cfg.FD), unix.F_DUPFD_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("failed to dup TUN fd: %w", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	s := &stackSession{
		tunFD: tunFD,
		stack: stack.New(stack.Options{
			NetworkProtocols:   []stack.NetworkProtocolFactory{ipv4.NewProtocol, ipv6.NewProtocol},
			TransportProtocols: []stack.TransportProtocolFactory{tcp.NewProtocol, udp.NewProtocol, icmp.NewProtocol4, icmp.NewProtocol6},
		}),
		fakeDNS: cfg.FakeDNS.AsSlice(),
		ctx:     ctx,
		cancel:  cancel,
		mgr:     workerManager,
	}
	if err := s.configure(cfg); err != nil {
		_ = s.Close()
		return nil, err
	}

	return s, nil
}

func (s *stackSession) configure(cfg TunConfig) error {
	link, err := fdbased.New(&fdbased.Options{
		FDs: []int{s.tunFD},
		MTU: cfg.MTU,
		ClosedFunc: func(err tcpip.Error) {
			if s.ctx.Err() == nil {
				log.Errorf("atun: failed to read from TUN: %s", err)
			}
		},
	})
	if err != nil {
		return fmt.Errorf("failed to create fdbased endpoint: %w", err)
	}

	moderateRecv := tcpip.TCPModerateReceiveBufferOption(false)
	if err := s.stack.SetTransportProtocolOption(tcp.ProtocolNumber, &moderateRecv); err != nil {
		return fmt.Errorf("failed to set tcp moderate receive buffer: %s", err)
	}

	// Set the handlers before creating the NIC, as that starts packet processing.
	s.stack.SetTransportProtocolHandler(tcp.ProtocolNumber, newTCPForwarder(s).HandlePacket)
	s.stack.SetTransportProtocolHandler(udp.ProtocolNumber, newUDPForwarder(s))
	s.stack.SetTransportProtocolHandler(icmp.ProtocolNumber4, newICMPHandler(s))
	s.stack.SetTransportProtocolHandler(icmp.ProtocolNumber6, newICMPHandler(s))

	if err := s.stack.CreateNIC(tunNICID, link); err != nil {
		return fmt.Errorf("failed to create NIC: %s", err)
	}
	if err := s.addAddress(ipv4.ProtocolNumber, cfg.Addr); err != nil {
		return err
	}
	if err := s.addAddress(ipv6.ProtocolNumber, cfg.Addr6); err != nil {
		return err
	}
	// Accept packets to any destination and reply from that address.
	if err := s.stack.SetPromiscuousMode(tunNICID, true); err != nil {
		return fmt.Errorf("failed to set promiscuous: %s", err)
	}
	if err := s.stack.SetSpoofing(tunNICID, true); err != nil {
		return fmt.Errorf("failed to set spoofing: %s", err)
	}
	s.stack.SetRouteTable([]tcpip.Route{
		{Destination: header.IPv4EmptySubnet, NIC: tunNICID},
		{Destination: header.IPv6EmptySubnet, NIC: tunNICID},
	})

	return nil
}

func (s *stackSession) addAddress(protocol tcpip.NetworkProtocolNumber, addr netip.Addr) error {
	if err := s.stack.AddProtocolAddress(tunNICID, tcpip.ProtocolAddress{
		Protocol:          protocol,
		AddressWithPrefix: tcpip.AddrFromSlice(addr.AsSlice()).WithPrefix(),
	}, stack.AddressProperties{}); err != nil {
		return fmt.Errorf("failed to add TUN address %s: %s", addr, err)
	}

	return nil
}

func (s *stackSession) queueFor(v6 bool) *Queue {
	if v6 {
		return s.queue6.Load()
	}
	return s.queue4.Load()
}

// runWorker runs fn in a worker that Close waits for, unless the session is closed.
func (s *stackSession) runWorker(name string, fn func()) bool {
	s.workersLock.Lock()
	defer s.workersLock.Unlock()
	if s.ctx.Err() != nil {
		return false
	}
	s.workers.Add(1)

	// The manager restarts workers after a panic, but a flow cannot be resumed.
	var once sync.Once
	s.mgr.Go(name, func(_ *mgr.WorkerCtx) error {
		once.Do(func() {
			defer s.workers.Done()
			fn()
		})
		return nil
	})

	return true
}

// waitForWorkers aborts all endpoints until the workers are done. Aborting them once could miss
// a handshake that is just starting, which would then take two minutes to fail.
func (s *stackSession) waitForWorkers() {
	done := make(chan struct{})
	go func() {
		s.workers.Wait()
		close(done)
	}()

	for {
		for _, ep := range s.stack.RegisteredEndpoints() {
			ep.Abort()
		}

		select {
		case <-done:
			return
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func (s *stackSession) Close() error {
	s.workersLock.Lock()
	s.cancel()
	s.workersLock.Unlock()

	TeardownFlowTable()
	s.waitForWorkers()
	s.stack.Close()
	s.stack.Wait()

	// Close the TUN last, as the stack reads from it until Wait returns.
	if err := unix.Close(s.tunFD); err != nil {
		return fmt.Errorf("failed to close TUN fd: %w", err)
	}
	return nil
}
