//go:build android

package service

import (
	"github.com/safing/portmaster/service/routing"
	"github.com/safing/portmaster/service/wireguard"
)

// Routing returns the routing module.
func (i *Instance) Routing() *routing.Routing {
	return i.routing
}

// WireGuard returns the wireguard module.
func (i *Instance) WireGuard() *wireguard.WireGuard {
	return i.wireguard
}
