//go:build android

package wireguard

import (
	"golang.zx2c4.com/wireguard/conn"

	"github.com/safing/portmaster/base/utils/aprotect"
)

// protectedBind protects the UDP sockets before the first handshake is sent on them.
type protectedBind struct {
	conn.Bind
}

func newProtectedBind() *protectedBind {
	return &protectedBind{Bind: conn.NewStdNetBind()}
}

// Open implements conn.Bind.
func (b *protectedBind) Open(port uint16) ([]conn.ReceiveFunc, uint16, error) {
	// aprotect allows any socket without a protector.
	if !aprotect.HasProtector() {
		return nil, 0, ErrNoProtector
	}
	fns, actual, err := b.Bind.Open(port)
	if err != nil {
		return nil, 0, err
	}
	if !b.protect() {
		_ = b.Bind.Close()
		return nil, 0, ErrProtect
	}
	return fns, actual, nil
}

func (b *protectedBind) protect() bool {
	sockets, ok := b.Bind.(conn.PeekLookAtSocketFd)
	if !ok {
		return false
	}

	protected := false
	for _, look := range []func() (int, error){sockets.PeekLookAtSocketFd4, sockets.PeekLookAtSocketFd6} {
		fd, ok := lookFD(look)
		if !ok {
			continue
		}
		if !aprotect.ProtectFD(fd) {
			return false
		}
		protected = true
	}
	return protected
}

// lookFD returns the fd of a socket. Peeking at a missing socket panics.
func lookFD(look func() (int, error)) (fd int, ok bool) {
	defer func() {
		if recover() != nil {
			fd, ok = -1, false
		}
	}()
	fd, err := look()
	return fd, err == nil && fd >= 0
}
