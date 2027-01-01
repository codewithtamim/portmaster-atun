//go:build android

package anet

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/safing/portmaster/base/log"
	"github.com/safing/portmaster/base/utils"
)

var (
	provider atomic.Pointer[Provider]
	notifier atomic.Pointer[Notifier]

	mu            sync.RWMutex
	cachedIfaces  []net.Interface
	cachedAddrs   map[string][]net.Addr // By interface name.
	nat64Prefix   netip.Prefix
	uplinkName    string // Last known uplink, kept while there is none.
	uplinkPresent bool

	uplinkChanged  = utils.NewBroadcastFlag()
	uplinkReturned = utils.NewBroadcastFlag()

	errInterfaceNotFound = errors.New("interface not found")
)

// UplinkChangedFlag returns a flag that is set when the uplink moves to another
// interface. Android may do so without any change to the interfaces themselves.
func UplinkChangedFlag() *utils.Flag {
	return uplinkChanged.NewFlag()
}

// UplinkReturnedFlag returns a flag that is set when the uplink moves to another
// interface or when there is an uplink again, even if it is the same as before.
func UplinkReturnedFlag() *utils.Flag {
	return uplinkReturned.NewFlag()
}

// UplinkName returns the interface name of the last known uplink.
func UplinkName() string {
	mu.RLock()
	defer mu.RUnlock()
	return uplinkName
}

func uplinkOf(list []NetworkInterface) *NetworkInterface {
	for i := range list {
		if list[i].Uplink {
			return &list[i]
		}
	}
	return nil
}

func updateUplink(uplink *NetworkInterface) (moved, appeared bool) {
	mu.Lock()
	defer mu.Unlock()

	appeared = uplink != nil && !uplinkPresent
	uplinkPresent = uplink != nil
	if uplink == nil {
		return false, false
	}
	moved = uplinkName != "" && uplinkName != uplink.Name
	uplinkName = uplink.Name
	return moved, appeared
}

func updateCache(list []NetworkInterface) {
	ifaces := make([]net.Interface, 0, len(list))
	addrs := make(map[string][]net.Addr, len(list))
	for i := range list {
		iface, ifaceAddrs := list[i].ToNetInterface()
		if iface.Index == 0 {
			// The app sends 0 if it does not know the index.
			iface.Index = i + 1
		}
		ifaces = append(ifaces, iface)
		addrs[iface.Name] = ifaceAddrs
	}

	mu.Lock()
	defer mu.Unlock()
	cachedIfaces = ifaces
	cachedAddrs = addrs
	nat64Prefix = nat64PrefixOf(uplinkOf(list))
}

func refreshCache() {
	p := provider.Load()
	if p == nil {
		return
	}
	var list []NetworkInterface
	if err := json.Unmarshal([]byte((*p).GetInterfacesJSON()), &list); err != nil {
		log.Warningf("anet: failed to parse provider interfaces JSON: %s", err)
		return
	}
	updateCache(list)
}

// RegisterProvider sets the interface provider. Nil removes it.
func RegisterProvider(p Provider) {
	if utils.IsNilCallback(p) {
		provider.Store(nil)
		return
	}
	provider.Store(&p)
}

// HasProvider returns whether an interface provider is registered.
func HasProvider() bool {
	return provider.Load() != nil
}

// RegisterNotifier sets the network change notifier. Nil removes it.
func RegisterNotifier(n Notifier) {
	if utils.IsNilCallback(n) {
		notifier.Store(nil)
		return
	}
	notifier.Store(&n)
}

// TriggerNetworkChange calls the registered notifier.
func TriggerNetworkChange() {
	if n := notifier.Load(); n != nil {
		(*n).OnNetworkChange()
	}
}

// UpdateInterfaces sets the current interfaces and calls the registered notifier.
func UpdateInterfaces(list []NetworkInterface) {
	updateCache(list)
	moved, appeared := updateUplink(uplinkOf(list))
	if moved {
		log.Infof("anet: uplink moved to %s", UplinkName())
		uplinkChanged.NotifyAndReset()
	}
	if moved || appeared {
		uplinkReturned.NotifyAndReset()
	}

	TriggerNetworkChange()
}

// UpdateInterfacesJSON is like UpdateInterfaces, but takes a JSON encoded []NetworkInterface.
func UpdateInterfacesJSON(jsonStr string) error {
	var list []NetworkInterface
	err := json.Unmarshal([]byte(jsonStr), &list)
	if err != nil {
		log.Warningf("anet: failed to parse interfaces JSON: %s", err)
		return err
	}
	UpdateInterfaces(list)
	return nil
}

// Interfaces returns the interfaces of the provider. It falls back to the last
// known ones and then to the system.
func Interfaces() ([]net.Interface, error) {
	refreshCache()

	mu.RLock()
	ifaces := slices.Clone(cachedIfaces)
	mu.RUnlock()
	if ifaces != nil {
		return ifaces, nil
	}
	return net.Interfaces()
}

// InterfaceAddrs returns the addresses of all interfaces, using the same
// sources as Interfaces.
func InterfaceAddrs() ([]net.Addr, error) {
	refreshCache()

	mu.RLock()
	var addrs []net.Addr
	for i := range cachedIfaces {
		addrs = append(addrs, cachedAddrs[cachedIfaces[i].Name]...)
	}
	mu.RUnlock()
	if addrs != nil {
		return addrs, nil
	}
	return net.InterfaceAddrs()
}

// AddrsForInterface returns the last known addresses of the interface with the
// given name. It falls back to the system.
func AddrsForInterface(name string) ([]net.Addr, error) {
	mu.RLock()
	known := cachedAddrs // Replaced on changes, never modified.
	mu.RUnlock()
	if known == nil {
		iface, err := net.InterfaceByName(name)
		if err != nil {
			return nil, err
		}
		return iface.Addrs()
	}

	addrs, ok := known[name]
	if !ok {
		return nil, fmt.Errorf("%w: %q", errInterfaceNotFound, name)
	}
	return slices.Clone(addrs), nil
}
