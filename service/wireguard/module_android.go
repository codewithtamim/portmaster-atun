//go:build android

package wireguard

import (
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/safing/portmaster/base/api"
	"github.com/safing/portmaster/base/config"
	"github.com/safing/portmaster/base/log"
	"github.com/safing/portmaster/base/runtime"
	"github.com/safing/portmaster/service/mgr"
	"github.com/safing/portmaster/service/netenv"
	"github.com/safing/portmaster/service/routing"
)

// WireGuard runs the userspace WireGuard device.
type WireGuard struct {
	mgr      *mgr.Manager
	instance instance

	EventConnected *mgr.EventMgr[struct{}]

	// wake wakes the supervisor. One pending wake covers all further changes.
	wake chan struct{}

	sleeping atomic.Bool

	networkDirty atomic.Bool

	vpn vpnState

	profileLock sync.Mutex
	wanted      *Profile
	// rejected is whether the selected config was refused. It still counts as
	// selected, as traffic would go out directly otherwise.
	rejected bool

	// liveStack is the stack to dial through. It is nil while no device is up.
	liveStack atomic.Pointer[netStack]

	// The following fields are only used by the supervisor.
	session  *session
	failures int
	retryAt  time.Time
	// tried is the profile that failures and retryAt belong to.
	tried *Profile

	publishUpdate runtime.PushFunc
	pushLock      sync.Mutex
	lastPushed    pushedState
	lastPushedAt  time.Time
}

// pushedState is the part of a Snapshot that is pushed at once when it changes.
type pushedState struct {
	State   State
	Profile Meta
	ErrCode string
}

// Manager returns the module manager.
func (w *WireGuard) Manager() *mgr.Manager { return w.mgr }

// Start starts the module.
func (w *WireGuard) Start() error {
	w.mgr.Go("wireguard supervisor", w.supervisor)
	w.mgr.Go("wireguard network watcher", w.networkWatcher)

	w.instance.Routing().EventTargetChanged.AddCallback(
		"wake wireguard on routing target change",
		func(_ *mgr.WorkerCtx, _ routing.Target) (bool, error) {
			w.nudge()
			return false, nil
		},
	)

	return nil
}

// Stop stops the module. The supervisor tears down the device when it exits.
func (w *WireGuard) Stop() error { return nil }

func (w *WireGuard) prep() error {
	if err := registerConfig(); err != nil {
		return err
	}
	return w.registerAPI()
}

func (w *WireGuard) networkWatcher(ctx *mgr.WorkerCtx) error {
	flag := netenv.GetNetworkChangedFlag()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-flag.Signal():
			flag.Refresh()
			w.networkDirty.Store(true)
			w.nudge()
		}
	}
}

// SetSleep sets the sleep mode of the module.
func (w *WireGuard) SetSleep(enabled bool) {
	if w.sleeping.Swap(enabled) && !enabled {
		w.nudge()
	}
}

func (w *WireGuard) nudge() {
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

func (w *WireGuard) wantedProfile() *Profile {
	w.profileLock.Lock()
	defer w.profileLock.Unlock()
	return w.wanted
}

func (w *WireGuard) setWanted(profile *Profile) {
	w.profileLock.Lock()
	defer w.profileLock.Unlock()
	w.wanted = profile
	w.rejected = false
	w.updateSelectionLocked()
}

func (w *WireGuard) setRejected() {
	w.profileLock.Lock()
	defer w.profileLock.Unlock()
	w.wanted = nil
	w.rejected = true
	w.updateSelectionLocked()
}

func (w *WireGuard) updateSelection() {
	w.profileLock.Lock()
	defer w.profileLock.Unlock()
	w.updateSelectionLocked()
}

// updateSelectionLocked keeps a removed config selected while WireGuard is the
// routing target, so that traffic stays blocked.
func (w *WireGuard) updateSelectionLocked() {
	switch {
	case w.wanted != nil || w.rejected:
		setConfigSelected(true)
	case routing.Current() != routing.TargetWireGuard:
		setConfigSelected(false)
	}
}

// InstallProfile validates and stores a profile, which the supervisor then applies.
// The document holds the private key and must never be logged.
func InstallProfile(doc string) error {
	if module == nil {
		return ErrUnsupported
	}

	profile, err := ParseProfile(doc)
	if err != nil {
		module.setRejected()
		module.nudge()
		return err
	}

	module.setWanted(profile)
	log.Infof("wireguard: installed profile %q", profile.Name)
	module.nudge()

	return nil
}

// ClearProfile removes the installed profile and takes the device down.
func ClearProfile() error {
	if module == nil {
		return ErrUnsupported
	}

	module.setWanted(nil)
	log.Info("wireguard: cleared profile")
	module.nudge()

	return nil
}

func (w *WireGuard) publish(s *Snapshot) {
	previous := Status()
	current.Store(s)
	if previous.State != s.State {
		log.Infof("wireguard: %s -> %s", previous.State, s.State)
	}
	w.pushState(s)
	if previous.State != StateConnected && s.State == StateConnected {
		w.EventConnected.Submit(struct{}{})
	}
}

var (
	module     *WireGuard
	shimLoaded atomic.Bool

	errOnlyOneInstance = errors.New("only one instance allowed")
)

// New returns a new WireGuard module.
func New(instance instance) (*WireGuard, error) {
	if !shimLoaded.CompareAndSwap(false, true) {
		return nil, errOnlyOneInstance
	}
	m := mgr.New("WireGuard")
	module = &WireGuard{
		mgr:            m,
		instance:       instance,
		EventConnected: mgr.NewEventMgr[struct{}]("wireguard connected", m),
		wake:           make(chan struct{}, 1),
	}

	if err := module.prep(); err != nil {
		return nil, err
	}

	return module, nil
}

type instance interface {
	API() *api.API
	Config() *config.Config
	NetEnv() *netenv.NetEnv
	Routing() *routing.Routing
}
