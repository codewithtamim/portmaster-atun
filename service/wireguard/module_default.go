//go:build !android

package wireguard

import (
	"github.com/safing/portmaster/base/api"
	"github.com/safing/portmaster/base/config"
	"github.com/safing/portmaster/service/mgr"
	"github.com/safing/portmaster/service/netenv"
)

// WireGuard is an inert module on this platform.
type WireGuard struct{}

// New returns the inert module.
func New(_ instance) (*WireGuard, error) {
	return &WireGuard{}, nil
}

// Manager returns nil, so that the service group skips this module.
func (w *WireGuard) Manager() *mgr.Manager { return nil }

// Start does nothing on this platform.
func (w *WireGuard) Start() error { return nil }

// Stop does nothing on this platform.
func (w *WireGuard) Stop() error { return nil }

// InstallProfile is not supported on this platform.
func InstallProfile(_ string) error { return ErrUnsupported }

// ClearProfile is not supported on this platform.
func ClearProfile() error { return ErrUnsupported }

type instance interface {
	API() *api.API
	Config() *config.Config
	NetEnv() *netenv.NetEnv
}
