//go:build android

package captain

import (
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/safing/portmaster/base/utils"
	"github.com/safing/portmaster/service/mgr"
	"github.com/safing/portmaster/service/netenv"
	"github.com/safing/portmaster/spn/access"
)

// signedOutRetryLimit is the maximum wait while logged out, in case an account
// update is missed.
const signedOutRetryLimit = 10 * time.Minute

// clientRetryWait returns the delay before connecting again and a channel that ends it
// early. While logged out, only an account update does.
func clientRetryWait() (time.Duration, <-chan struct{}) {
	user, err := access.GetUser()
	switch {
	case err != nil || !user.IsLoggedIn():
		return signedOutRetryLimit, retrySignal(signedOutRetryLimit, nil, nil)
	case connectivityOf(netenv.GetOnlineStatus()) == connectivityNone:
		// Not a failure. Coming online ends the wait.
		return connectRetryMax, retrySignal(connectRetryMax, networkReturned(), retryFlag.Signal())
	default:
		delay := connectRetryDelay(int(clientRetryFailures.Add(1)) - 1)
		return delay, retrySignal(delay, networkReturned(), retryFlag.Signal())
	}
}

var (
	clientRetryFailures atomic.Int32

	// retryAccountUpdates is only used by the client manager.
	retryAccountUpdates *mgr.EventSubscription[struct{}]
)

func clientRetryReset() {
	clientRetryFailures.Store(0)
	if retryAccountUpdates != nil {
		retryAccountUpdates.Cancel()
		retryAccountUpdates = nil
	}
}

// retrySignal returns a channel that is closed on an account update or when one of
// the given channels is, but not after the limit.
func retrySignal(limit time.Duration, returned, changed <-chan struct{}) <-chan struct{} {
	if retryAccountUpdates == nil {
		retryAccountUpdates = access.SubscribeAccountUpdates()
	}
	// Drop updates of the failed attempt itself, as it would repeat without a delay.
	select {
	case <-retryAccountUpdates.Events():
	default:
	}

	signal := make(chan struct{})
	updated := retryAccountUpdates.Events()
	module.mgr.Go("wait for connect retry", func(w *mgr.WorkerCtx) error {
		select {
		case <-updated:
		case <-returned:
		case <-changed:
		case <-time.After(limit):
			return nil
		case <-w.Done():
			return nil
		}
		close(signal)
		return nil
	})
	return signal
}

// retryNotifier is notified when the connectivity improves or a setting for
// choosing the home hub changes.
var (
	retryNotifier = utils.NewBroadcastFlag()
	retryFlag     = retryNotifier.NewFlag()
)

type connectivity uint8

const (
	connectivityNone connectivity = iota
	connectivityUnclear
	connectivityOnline
)

func connectivityOf(status netenv.OnlineStatus) connectivity {
	switch status {
	case netenv.StatusOffline, netenv.StatusLimited:
		return connectivityNone
	case netenv.StatusSemiOnline, netenv.StatusOnline:
		return connectivityOnline
	case netenv.StatusUnknown, netenv.StatusPortal:
		return connectivityUnclear
	default:
		return connectivityUnclear
	}
}

// homeHubSettings holds the settings that establishHomeHub uses.
type homeHubSettings struct {
	policy    []string
	community bool
	routing   string
}

func currentHomeHubSettings() homeHubSettings {
	return homeHubSettings{
		policy:    cfgOptionHomeHubPolicy(),
		community: cfgOptionUseCommunityNodes(),
		routing:   cfgOptionRoutingAlgorithm(),
	}
}

func (s homeHubSettings) equal(other homeHubSettings) bool {
	return slices.Equal(s.policy, other.policy) && s.community == other.community && s.routing == other.routing
}

// watchRetryEvents must only be called once.
func watchRetryEvents() {
	var lock sync.Mutex
	lastConnectivity := connectivityOf(netenv.GetOnlineStatus())
	lastSettings := currentHomeHubSettings()

	module.instance.NetEnv().EventOnlineStatusChange.AddCallback("retry connecting when online", func(*mgr.WorkerCtx, netenv.OnlineStatus) (bool, error) {
		lock.Lock()
		defer lock.Unlock()

		// Callbacks may run in any order, so use the current status.
		current := connectivityOf(netenv.GetOnlineStatus())
		if current > lastConnectivity {
			retryNotifier.NotifyAndReset()
		}
		lastConnectivity = current
		return false, nil
	})
	module.instance.Config().EventConfigChange.AddCallback("retry connecting with new settings", func(*mgr.WorkerCtx, struct{}) (bool, error) {
		lock.Lock()
		defer lock.Unlock()

		current := currentHomeHubSettings()
		if !current.equal(lastSettings) {
			retryNotifier.NotifyAndReset()
		}
		lastSettings = current
		return false, nil
	})
}

const connectRetryMax = 5 * time.Minute

// connectRetryDelay doubles the delay with every failure, up to connectRetryMax.
func connectRetryDelay(failures int) time.Duration {
	delay := clientRetryConnectBackoffDuration
	for i := 0; i < failures && delay < connectRetryMax; i++ {
		delay *= 2
	}
	if delay > connectRetryMax {
		return connectRetryMax
	}
	return delay
}
