//go:build !android

package routing

import (
	"github.com/safing/portmaster/base/api"
	"github.com/safing/portmaster/base/config"
	"github.com/safing/portmaster/service/mgr"
)

// Routing does nothing, as routing targets are only available on Android.
type Routing struct{}

// New returns a new routing module.
func New(_ instance) (*Routing, error) {
	return &Routing{}, nil
}

// Manager returns nil, so that the service group skips this module.
func (r *Routing) Manager() *mgr.Manager { return nil }

// Start starts the module.
func (r *Routing) Start() error { return nil }

// Stop stops the module.
func (r *Routing) Stop() error { return nil }

type instance interface {
	API() *api.API
	Config() *config.Config
}
