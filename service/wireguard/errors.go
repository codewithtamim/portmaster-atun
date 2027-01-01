// Package wireguard runs a userspace WireGuard device as a routing target.
// The device only runs on Android. On other platforms the module is inert.
package wireguard

import "errors"

// Errors.
var (
	ErrNotConnected = errors.New("wireguard: tunnel is not connected")
	ErrBadProfile   = errors.New("wireguard: invalid profile")
	ErrSplitTunnel  = errors.New("config routes only some addresses; split tunneling is not supported")
	ErrUnsupported  = errors.New("wireguard: not supported on this platform")
	ErrResolve      = errors.New("wireguard: endpoint did not resolve")
	ErrNoProtector  = errors.New("wireguard: socket protector not registered")
	ErrProtect      = errors.New("wireguard: failed to protect tunnel socket")
)
