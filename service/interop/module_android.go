//go:build android

package interop

import "github.com/safing/portmaster/service/mgr"

// Interoperability does nothing on Android.
type Interoperability struct {
	mgr *mgr.Manager
}

// New returns a new interoperability module.
func New(_ any) (*Interoperability, error) {
	return &Interoperability{mgr: mgr.New("Interop")}, nil
}

// Manager returns the module manager.
func (u *Interoperability) Manager() *mgr.Manager {
	return u.mgr
}

// Start starts the module.
func (u *Interoperability) Start() error {
	return nil
}

// Stop stops the module.
func (u *Interoperability) Stop() error {
	return nil
}
