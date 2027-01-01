//go:build android

package captain

import "github.com/safing/portmaster/base/utils/anet"

var uplinkChangedFlag = anet.UplinkChangedFlag()

// uplinkChanged returns a channel that is closed when the uplink changed. The home
// hub connection is then dead, but may still answer pings for a few seconds.
func uplinkChanged() <-chan struct{} {
	return uplinkChangedFlag.Signal()
}

func ackUplinkChanged() {
	uplinkChangedFlag.Refresh()
}

// networkReturnedFlag is also set when the same network comes back.
var networkReturnedFlag = anet.UplinkReturnedFlag()

func networkReturned() <-chan struct{} {
	return networkReturnedFlag.Signal()
}

// ackNetworkReturned must be called before connecting, so that a network that
// returns or a setting that changes while connecting ends the next retry delay.
func ackNetworkReturned() {
	networkReturnedFlag.Refresh()
	retryFlag.Refresh()
}
