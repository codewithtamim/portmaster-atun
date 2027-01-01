//go:build android

package netenv

import (
	"net"
	"time"

	"github.com/safing/portmaster/base/utils/anet"
)

var (
	monitorNetworkChangeOnlineTicker  = time.NewTicker(time.Second)
	monitorNetworkChangeOfflineTicker = time.NewTicker(time.Second)
)

type anetNotifier struct{}

func (a *anetNotifier) OnNetworkChange() {
	TriggerNetworkChangeCheck()
}

func init() {
	// Network changes are reported by Android.
	monitorNetworkChangeOnlineTicker.Stop()
	monitorNetworkChangeOfflineTicker.Stop()

	anet.RegisterNotifier(&anetNotifier{})
}

func osGetInterfaceAddrs() ([]net.Addr, error) {
	return anet.InterfaceAddrs()
}

func osGetNetworkInterfaces() ([]net.Interface, error) {
	return anet.Interfaces()
}

func osGetAddrsForInterface(iface *net.Interface) ([]net.Addr, error) {
	return anet.AddrsForInterface(iface.Name)
}

// osTracerouteSupported returns false, as Android apps cannot open raw sockets.
func osTracerouteSupported() bool {
	return false
}
