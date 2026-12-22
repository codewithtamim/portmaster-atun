//go:build android

package crew

import (
	"context"
	"sync"

	"github.com/safing/portmaster/base/log"
	"github.com/safing/portmaster/spn/navigator"
)

type hopProfile = string

// fitStickiedHub returns nil if the stickied route was requested with a different
// profile. Call it before FindRoutes, which may change the profile.
func fitStickiedHub(ctx context.Context, t *Tunnel, sticksTo *stickyHub) *stickyHub {
	if t.connInfo.TunnelOpts != nil {
		t.requestedProfile = t.connInfo.TunnelOpts.RoutingProfile
	}
	if sticksTo != nil && !sticksTo.Avoid && !stickyRouteFits(sticksTo, t.requestedProfile) {
		log.Tracer(ctx).Tracef("spn/crew: stickied route does not match %s", t.requestedProfile)
		return nil
	}
	return sticksTo
}

// stickyRouteFits compares the requested profiles, as the algorithm of the route
// may have been changed by FindRoutes.
func stickyRouteFits(sticksTo *stickyHub, requestedProfile string) bool {
	if sticksTo == nil || sticksTo.Route == nil || len(sticksTo.Route.Path) == 0 {
		return false
	}
	return sticksTo.Profile == requestedProfile
}

// ClearStickyHubs removes all stickied hubs, so that new routes are used at once.
func ClearStickyHubs() {
	clearStickyHubs()
}

var (
	routeHook     func(hops int, exitCountry string)
	routeHookLock sync.Mutex
)

// RegisterRouteHook registers a function that is called with the hop count and
// exit country of every established route.
func RegisterRouteHook(fn func(hops int, exitCountry string)) {
	routeHookLock.Lock()
	defer routeHookLock.Unlock()

	if routeHook == nil {
		routeHook = fn
	} else {
		log.Error("spn/crew: route hook already registered")
	}
}

func publishEstablishedRoute(route *navigator.Route, pin *navigator.Pin) {
	if route == nil {
		return
	}

	routeHookLock.Lock()
	hook := routeHook
	routeHookLock.Unlock()

	if hook != nil {
		hook(len(route.Path), pinCountryName(pin))
	}
}

func pinCountryName(pin *navigator.Pin) string {
	if pin == nil {
		return ""
	}
	if pin.LocationV4 != nil && pin.LocationV4.Country.Name != "" {
		return pin.LocationV4.Country.Name
	}
	if pin.LocationV6 != nil {
		return pin.LocationV6.Country.Name
	}
	return ""
}
