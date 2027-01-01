//go:build android

package resolver

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/safing/portmaster/base/database"
	"github.com/safing/portmaster/base/database/query"
	"github.com/safing/portmaster/base/log"
	"github.com/safing/portmaster/base/utils/aprotect"
	"github.com/safing/portmaster/service/mgr"
	"github.com/safing/portmaster/service/netenv"
	"github.com/safing/portmaster/service/network/netutils"
	"github.com/safing/portmaster/service/routing"
)

// ErrSPNLockdown is returned while the routing lockdown waits for the SPN. It
// wraps ErrContinue: the next resolver is asked and no failure is counted.
var ErrSPNLockdown = fmt.Errorf("%w: SPN not ready, lookups are held by routing lockdown", ErrContinue)

type routeState struct {
	useSPNLookups bool
	spnReady      bool
	target        routing.Target
	lockdown      bool
}

func currentRouteState() routeState {
	return routeState{
		useSPNLookups: useSpnLookups(),
		spnReady:      module.instance.SPNReady(),
		target:        routing.Current(),
		lockdown:      routing.Lockdown(),
	}
}

func (s routeState) holdsLookups() bool {
	return s.target == routing.TargetSPN && s.useSPNLookups && !s.spnReady && s.lockdown
}

type lockdownExemptKey struct{}

// lockdownExemptDomains holds the domains the SPN needs in order to connect.
var lockdownExemptDomains = []string{
	"safing.io.",
	"safing.net.",
}

func lockdownExemptDomain(fqdn string) bool {
	fqdn = strings.ToLower(fqdn)
	// The SPN does not connect while offline, so the online check must work.
	if fqdn == netenv.DNSTestDomain || netenv.IsConnectivityDomain(fqdn) {
		return true
	}
	for _, domain := range lockdownExemptDomains {
		if fqdn == domain || strings.HasSuffix(fqdn, "."+domain) {
			return true
		}
	}
	return false
}

// spnLockdownGate holds queries to global resolvers while the routing lockdown waits for the SPN.
// Exempt queries must use the returned context.
func spnLockdownGate(ctx context.Context, q *Query, resolver *Resolver) (context.Context, error) {
	switch {
	case !currentRouteState().holdsLookups(),
		resolver.Info.Source == ServerSourceEnv,
		resolver.Info.Source == ServerSourceMDNS,
		!resolver.Info.IPScope.IsGlobal():
		return ctx, nil
	case lockdownExemptDomain(q.FQDN):
		return context.WithValue(ctx, lockdownExemptKey{}, true), nil
	default:
		return ctx, ErrSPNLockdown
	}
}

func queryResolver(ctx context.Context, q *Query, resolver *Resolver) (*RRCache, error) {
	ctx, err := spnLockdownGate(ctx, q, resolver)
	if err != nil {
		return nil, err
	}

	rrCache, err := resolver.Conn.Query(ctx, q)
	if isCertificateTimeError(err) {
		lastCertificateTimeError.Store(time.Now().UnixNano())
	}
	if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
		// The resolver timed out, not the lookup. Let the next one answer.
		return nil, ErrTimeout
	}
	return rrCache, err
}

func routeResolverDialer(d *net.Dialer) *net.Dialer {
	d.ControlContext = func(ctx context.Context, _, address string, c syscall.RawConn) error {
		state := currentRouteState()
		switch {
		case state.useSPNLookups && state.spnReady,
			state.target == routing.TargetWireGuard:
			// The TUN carries the connection.
			return nil
		case state.holdsLookups() && ctx.Value(lockdownExemptKey{}) == nil && globalAddress(address):
			return ErrSPNLockdown
		default:
			return aprotect.ProtectRawConn(c)
		}
	}
	return d
}

func globalAddress(address string) bool {
	addrPort, err := netip.ParseAddrPort(address)
	return err != nil || netutils.GetIPScope(addrPort.Addr().AsSlice()).IsGlobal()
}

func routeResolverTransport(tr *http.Transport) http.RoundTripper {
	tr.DialContext = routeResolverDialer(&net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	return &limitedTransport{tr}
}

// maxDoHResponse is the largest possible DNS message.
const maxDoHResponse = 64 << 10

// limitedTransport fails replies over maxDoHResponse, so that a resolver cannot
// use up the memory of the phone.
type limitedTransport struct {
	*http.Transport
}

func (t *limitedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.Transport.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	resp.Body = http.MaxBytesReader(nil, resp.Body, maxDoHResponse)
	return resp, nil
}

// reconnectOnRouteChange forces resolvers to reconnect when the route changes, as open connections stay on the old one.
func reconnectOnRouteChange() {
	ri, ok := module.instance.(interface{ Routing() *routing.Routing })
	if ok {
		ri.Routing().EventTargetChanged.AddCallback(
			"force resolver reconnect",
			func(wc *mgr.WorkerCtx, target routing.Target) (bool, error) {
				ForceResolverReconnect(wc.Ctx())
				log.Debugf("resolver: forced reconnect after routing target changed to %s", target)
				return false, nil
			},
		)
	}

	// Config change callbacks may run concurrently.
	var prevUseSPN, prevLockdown atomic.Bool
	prevUseSPN.Store(useSpnLookups())
	prevLockdown.Store(routing.Lockdown())
	module.instance.Config().EventConfigChange.AddCallback(
		"force resolver reconnect",
		func(wc *mgr.WorkerCtx, _ struct{}) (bool, error) {
			useSPN, lockdown := useSpnLookups(), routing.Lockdown()
			useSPNChanged := prevUseSPN.Swap(useSPN) != useSPN
			lockdownChanged := prevLockdown.Swap(lockdown) != lockdown
			if useSPNChanged || lockdownChanged {
				ForceResolverReconnect(wc.Ctx())
				log.Debug("resolver: forced reconnect after dns/useSPN or routing lockdown change")
			}
			return false, nil
		},
	)

	module.instance.GetEventSPNConnected().AddCallback(
		"track spn ready",
		func(_ *mgr.WorkerCtx, _ struct{}) (bool, error) {
			spnWasReady.Store(true)
			return false, nil
		},
	)
	module.mgr.Go("reconnect resolvers on spn disconnect", watchSPNDisconnect)
}

var spnWasReady atomic.Bool

var spnStatusDB = database.NewInterface(&database.Options{Local: true, Internal: true})

// watchSPNDisconnect forces resolvers to reconnect when the SPN disconnects.
// There is no disconnect event, but the SPN pushes its status on every change.
func watchSPNDisconnect(wc *mgr.WorkerCtx) error {
	sub, err := spnStatusDB.Subscribe(query.New("runtime:spn/status"))
	if err != nil {
		log.Warningf("resolver: cannot watch the spn status: %s", err)
		return nil
	}
	defer func() {
		_ = sub.Cancel()
	}()

	spnWasReady.Store(module.instance.SPNReady())
	for {
		select {
		case <-wc.Done():
			return nil
		case r := <-sub.Feed:
			if r == nil {
				return nil
			}
			ready := module.instance.SPNReady()
			if spnWasReady.Swap(ready) && !ready {
				ForceResolverReconnect(wc.Ctx())
				log.Debug("resolver: forced reconnect after spn disconnected")
			}
		}
	}
}
