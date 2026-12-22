// Package routing manages where accepted connections are sent to on Android.
package routing

// Target defines where accepted connections are sent to.
type Target string

// Routing targets.
const (
	TargetDirect    Target = "direct"
	TargetSPN       Target = "spn"
	TargetWireGuard Target = "wireguard"
)

// Config keys.
const (
	CfgOptionTargetKey   = "routing/target"
	CfgOptionLockdownKey = "routing/lockdown"
)

// Targets holds all routing targets.
var Targets = [...]Target{TargetDirect, TargetSPN, TargetWireGuard}

// Valid returns whether the target is known.
func (t Target) Valid() bool {
	switch t {
	case TargetDirect, TargetSPN, TargetWireGuard:
		return true
	default:
		return false
	}
}

// String returns the config value of the target.
func (t Target) String() string {
	return string(t)
}
