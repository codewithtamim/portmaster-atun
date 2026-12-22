//go:build android

package network

// WireGuardRoute is the tunnel context of a connection sent through WireGuard.
type WireGuardRoute struct {
	Kind       string `json:"kind"`
	ConfigName string `json:"configName,omitempty"`
	Country    string `json:"country,omitempty"` // ISO code
	Endpoint   string `json:"endpoint,omitempty"`
	Address    string `json:"address,omitempty"`
}

// GetExitNodeID returns an empty string, as there is no SPN exit node.
func (r *WireGuardRoute) GetExitNodeID() string { return "" }

// StopTunnel does nothing, as WireGuard has no tunnel per connection.
func (r *WireGuardRoute) StopTunnel() error { return nil }
