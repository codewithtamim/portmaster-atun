//go:build android

package wireguard

import (
	"net"
	"net/netip"
	"slices"
	"sync/atomic"
	"time"

	"github.com/safing/portmaster/service/intel/geoip"
)

// State describes the lifecycle state of the device.
type State uint8

const (
	StateDown State = iota
	StateConnecting
	StateConnected
	// StateDegraded means that the peer stopped answering.
	StateDegraded
	// StateFailed means that the device could not be started and will be retried.
	StateFailed
)

// String returns the state name. The app depends on these names.
func (s State) String() string {
	switch s {
	case StateDown:
		return "down"
	case StateConnecting:
		return "connecting"
	case StateConnected:
		return "connected"
	case StateDegraded:
		return "degraded"
	case StateFailed:
		return "failed"
	default:
		return "unknown"
	}
}

// Route describes what to do with a connection while WireGuard is the routing target.
type Route uint8

const (
	RouteBlock Route = iota
	RouteTunnel
	// RouteBlockFamily is for an address family that the tunnel does not carry.
	RouteBlockFamily
)

// Snapshot is an immutable view of the device. It must not hold secrets.
type Snapshot struct {
	State         State     `json:"state"`
	Profile       Meta      `json:"profile"`
	Endpoint      string    `json:"endpoint"`
	LastHandshake time.Time `json:"lastHandshake"`
	RxBytes       uint64    `json:"rxBytes"`
	TxBytes       uint64    `json:"txBytes"`
	ErrCode       string    `json:"errCode"`
	ErrDetail     string    `json:"errDetail"`

	// endpoints holds the resolved peer endpoints, which must not be tunneled.
	endpoints []netip.Addr
	peerHost  string
}

const (
	ErrCodeNone          = ""
	ErrCodeResolve       = "resolve"
	ErrCodeDeviceUp      = "device_up"
	ErrCodeConfig        = "config"
	ErrCodeNoProtect     = "no_protector"
	ErrCodeHandshake     = "handshake"
	ErrCodeNoProfileC    = "no_profile"
	ErrCodeConfigRemoved = "config_removed"
)

var current atomic.Pointer[Snapshot]

func init() {
	current.Store(&Snapshot{State: StateDown})
}

// Status returns the current device state.
func Status() Snapshot {
	return *current.Load()
}

// ActivePeer returns the peer to show for connections routed via WireGuard.
func ActivePeer() (configName, host, address, country string) {
	snap := current.Load()
	configName = snap.Profile.Name
	host = snap.peerHost
	if len(snap.endpoints) == 0 {
		return configName, host, "", ""
	}
	address = snap.endpoints[0].String()
	loc, err := geoip.GetLocation(net.IP(snap.endpoints[0].AsSlice()))
	if err != nil || loc == nil {
		return configName, host, address, ""
	}
	return configName, host, address, loc.Country.Code
}

// RouteFor returns what to do with a connection to ip while WireGuard is the routing target.
func RouteFor(ip net.IP) Route {
	snapshot := current.Load()
	if snapshot.State != StateConnected {
		return RouteBlock
	}

	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return RouteBlock
	}
	addr = addr.Unmap()

	v4, v6 := snapshot.Profile.CapturesV4, snapshot.Profile.CapturesV6
	if addr.Is4() {
		if !v4 {
			return RouteBlockFamily
		}
	} else if !v6 {
		return RouteBlockFamily
	}

	return RouteTunnel
}

// IsEndpoint returns whether the given IP is a resolved peer endpoint.
func IsEndpoint(ip net.IP) bool {
	snapshot := current.Load()
	if len(snapshot.endpoints) == 0 {
		return false
	}

	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return false
	}
	addr = addr.Unmap()

	return slices.Contains(snapshot.endpoints, addr)
}

// StateView is the external representation of a Snapshot.
type StateView struct {
	State         string `json:"state"`
	Profile       Meta   `json:"profile"`
	Endpoint      string `json:"endpoint"`
	LastHandshake int64  `json:"lastHandshake"`
	RxBytes       uint64 `json:"rxBytes"`
	TxBytes       uint64 `json:"txBytes"`
	ErrCode       string `json:"errCode"`
	ErrDetail     string `json:"errDetail"`
}

// StateOf returns the external representation of the given snapshot.
func StateOf(s *Snapshot) StateView {
	view := StateView{
		State:     s.State.String(),
		Profile:   s.Profile,
		Endpoint:  s.Endpoint,
		RxBytes:   s.RxBytes,
		TxBytes:   s.TxBytes,
		ErrCode:   s.ErrCode,
		ErrDetail: s.ErrDetail,
	}
	if !s.LastHandshake.IsZero() {
		view.LastHandshake = s.LastHandshake.Unix()
	}
	return view
}
