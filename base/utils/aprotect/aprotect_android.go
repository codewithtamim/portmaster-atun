//go:build android

package aprotect

import (
	"context"
	"errors"
	"net"
	"net/http"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/safing/portmaster/base/utils"
)

var (
	protector atomic.Pointer[Protector]

	errProtectFailed = errors.New("aprotect: failed to protect socket")
)

func init() {
	// Protect all users of the default transport, such as http.DefaultClient.
	if transport, ok := http.DefaultTransport.(*http.Transport); ok {
		ApplyToTransport(transport)
	}
}

// RegisterProtector sets the socket protector. Nil removes it.
func RegisterProtector(p Protector) {
	if utils.IsNilCallback(p) {
		protector.Store(nil)
		return
	}
	protector.Store(&p)
}

// HasProtector returns whether a socket protector is registered.
func HasProtector() bool {
	return protector.Load() != nil
}

// ProtectFD protects the socket and returns whether it may be used.
func ProtectFD(fd int) bool {
	p := protector.Load()
	if p == nil {
		// Protection is only needed when the VPN is up. Failing here would
		// block all connections before that.
		return true
	}
	return (*p).Protect(int32(fd))
}

// ProtectRawConn protects the socket of the raw connection.
func ProtectRawConn(c syscall.RawConn) error {
	var protectErr error
	if err := c.Control(func(fd uintptr) {
		if !ProtectFD(int(fd)) {
			protectErr = errProtectFailed
		}
	}); err != nil {
		return err
	}
	return protectErr
}

// ApplyToDialer makes the dialer protect its sockets. Existing control functions are replaced.
func ApplyToDialer(dialer *net.Dialer) *net.Dialer {
	dialer.ControlContext = func(_ context.Context, _, _ string, c syscall.RawConn) error {
		return ProtectRawConn(c)
	}
	return dialer
}

// NewDialer returns a new dialer that protects its sockets.
func NewDialer() *net.Dialer {
	return ApplyToDialer(&net.Dialer{})
}

// ApplyToTransport replaces the dialer of the transport with one that protects its sockets.
func ApplyToTransport(transport *http.Transport) *http.Transport {
	// Use the timeouts of http.DefaultTransport.
	transport.DialContext = ApplyToDialer(&net.Dialer{
		Timeout:   30 * time.Second,
		KeepAlive: 30 * time.Second,
	}).DialContext
	return transport
}
