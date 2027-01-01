//go:build android

package atun

import (
	"context"
	"errors"
	"net"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"github.com/safing/portmaster/base/utils/aprotect"
	pmpacket "github.com/safing/portmaster/service/network/packet"
	"github.com/safing/portmaster/service/wireguard"
)

const (
	dialTimeout = 30 * time.Second

	udpIdleTimeout = 5 * time.Minute

	// tcpWaitTimeout is how long a half-closed TCP flow may be idle.
	tcpWaitTimeout = 60 * time.Second

	tcpRelayBufferSize = 20 << 10

	udpMaxSegmentSize = (1 << 16) - 1
)

// dialer must be used for all upstream connections, as unprotected sockets loop back into the TUN.
var dialer = aprotect.ApplyToDialer(&net.Dialer{
	KeepAliveConfig: net.KeepAliveConfig{
		Enable:   true,
		Idle:     tcpKeepaliveIdle,
		Interval: tcpKeepaliveInterval,
		Count:    tcpKeepaliveCount,
	},
})

var (
	tcpBufPool = sync.Pool{New: func() any {
		b := make([]byte, tcpRelayBufferSize)
		return &b
	}}
	udpBufPool = sync.Pool{New: func() any {
		b := make([]byte, udpMaxSegmentSize)
		return &b
	}}
)

type halfCloser interface {
	CloseRead() error
	CloseWrite() error
}

func dialForMark(ctx context.Context, info pmpacket.Info, mark int) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()

	network := "tcp"
	if info.Protocol == pmpacket.UDP {
		network = "udp"
	}

	if mark == MarkRerouteWireGuard {
		// Never fall back to a direct connection, as that would leak the traffic.
		return wireguard.DialContext(ctx, network, dstAddr(info))
	}
	if !aprotect.HasProtector() {
		return nil, ErrNoProtector
	}
	return dialer.DialContext(ctx, network, dstAddr(info))
}

func proxy(s *stackSession, appConn, upstream net.Conn, copyData func(dst, src net.Conn)) {
	done := make(chan struct{})
	if !s.runWorker("atun proxy upstream-to-app", func() {
		defer close(done)
		copyData(appConn, upstream)
	}) {
		return
	}
	copyData(upstream, appConn)
	<-done
}

func pipeTCP(dst, src net.Conn, halfClosed *atomic.Bool) {
	bp := tcpBufPool.Get().(*[]byte) //nolint:forcetypeassert
	defer tcpBufPool.Put(bp)

	for {
		if halfClosed.Load() {
			_ = src.SetReadDeadline(time.Now().Add(tcpWaitTimeout))
		}
		n, readErr := src.Read(*bp)
		if n > 0 {
			if _, err := dst.Write((*bp)[:n]); err != nil {
				break
			}
		}
		if readErr != nil {
			break
		}
	}

	if c, ok := src.(halfCloser); ok {
		_ = c.CloseRead()
	}
	if c, ok := dst.(halfCloser); ok {
		_ = c.CloseWrite()
	}
	halfClosed.Store(true)
	_ = dst.SetReadDeadline(time.Now().Add(tcpWaitTimeout))
}

func copyDatagrams(dst, src net.Conn) {
	if sc, ok := src.(syscall.Conn); ok {
		if raw, err := sc.SyscallConn(); err == nil {
			copyFromSocket(dst, raw)
			return
		}
	}

	bp := udpBufPool.Get().(*[]byte) //nolint:forcetypeassert
	defer udpBufPool.Put(bp)
	for {
		n, err := src.Read(*bp)
		if err != nil {
			return
		}
		if _, err = dst.Write((*bp)[:n]); err != nil {
			return
		}
	}
}

func copyFromSocket(dst net.Conn, raw syscall.RawConn) {
	for {
		bp, n, err := readFromSocket(raw)
		if err != nil {
			return
		}
		_, err = dst.Write((*bp)[:n])
		udpBufPool.Put(bp)
		if err != nil {
			return
		}
	}
}

// readFromSocket holds no buffer while waiting, so idle flows do not pin 64 KiB each.
// The caller must put the returned buffer back into udpBufPool.
func readFromSocket(raw syscall.RawConn) (bp *[]byte, n int, err error) {
	var readErr error
	err = raw.Read(func(fd uintptr) bool {
		bp = udpBufPool.Get().(*[]byte) //nolint:forcetypeassert
		n, readErr = unix.Read(int(fd), *bp)
		if errors.Is(readErr, unix.EAGAIN) {
			udpBufPool.Put(bp)
			return false
		}
		return true
	})
	if err != nil {
		return nil, 0, err
	}
	if readErr != nil {
		udpBufPool.Put(bp)
		return nil, 0, readErr
	}
	return bp, n, nil
}
