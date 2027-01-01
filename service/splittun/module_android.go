//go:build android

package splittun

import "github.com/safing/portmaster/service/mgr"

// SplitTunModule does nothing on Android.
type SplitTunModule struct {
	mgr *mgr.Manager
}

// New returns a new split tunnel module.
func New(_ any) (*SplitTunModule, error) {
	return &SplitTunModule{mgr: mgr.New("SplitTunModule")}, nil
}

// Manager returns the module manager.
func (s *SplitTunModule) Manager() *mgr.Manager {
	return s.mgr
}

// Start starts the module.
func (s *SplitTunModule) Start() error {
	return nil
}

// Stop stops the module.
func (s *SplitTunModule) Stop() error {
	return nil
}

// IsReady returns whether split tunneling is available.
func IsReady() bool {
	return false
}
