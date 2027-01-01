//go:build android

package routing

import (
	"errors"
	"sync/atomic"

	"github.com/safing/portmaster/base/api"
	"github.com/safing/portmaster/base/config"
	"github.com/safing/portmaster/base/log"
	"github.com/safing/portmaster/service/mgr"
	"github.com/safing/portmaster/service/updates"
)

// Errors.
var (
	ErrInvalidTarget   = errors.New("routing: target must be direct, spn or wireguard")
	errOnlyOneInstance = errors.New("only one instance allowed")
)

// Routing manages the routing target and enables the SPN accordingly.
type Routing struct {
	mgr      *mgr.Manager
	instance instance

	EventTargetChanged *mgr.EventMgr[Target]
}

// Manager returns the module manager.
func (r *Routing) Manager() *mgr.Manager { return r.mgr }

// Start starts the module.
func (r *Routing) Start() error {
	r.migrate()
	r.migrateLockdown()
	r.reconcile()
	r.restartSPNWithGeoIP()

	r.instance.Config().EventConfigChange.AddCallback(
		"reconcile routing target",
		func(_ *mgr.WorkerCtx, _ struct{}) (bool, error) {
			r.reconcile()
			return false, nil
		},
	)

	return nil
}

// Stop stops the module.
func (r *Routing) Stop() error { return nil }

func (r *Routing) prep() error {
	if err := registerConfig(); err != nil {
		return err
	}
	target := config.Concurrent.GetAsString(CfgOptionTargetKey, string(TargetDirect))
	targetOption.Store(&target)
	lockdown := config.Concurrent.GetAsBool(CfgOptionLockdownKey, true)
	lockdownOption.Store(&lockdown)
	return r.registerAPIEndpoints()
}

var (
	targetOption   atomic.Pointer[config.StringOption]
	lockdownOption atomic.Pointer[config.BoolOption]
)

// Current returns the routing target.
func Current() Target {
	option := targetOption.Load()
	if option == nil {
		return TargetDirect
	}
	t := Target((*option)())
	if !t.Valid() {
		return TargetDirect
	}
	return t
}

// Lockdown reports whether to block connections while the target is down.
func Lockdown() bool {
	option := lockdownOption.Load()
	return option == nil || (*option)()
}

// SetTarget sets the routing target.
func SetTarget(target Target) error {
	if !target.Valid() {
		return ErrInvalidTarget
	}
	return config.SetConfigOption(CfgOptionTargetKey, string(target))
}

var (
	module     *Routing
	shimLoaded atomic.Bool
)

// New returns a new routing module.
func New(instance instance) (*Routing, error) {
	if !shimLoaded.CompareAndSwap(false, true) {
		return nil, errOnlyOneInstance
	}
	m := mgr.New("Routing")
	module = &Routing{
		mgr:                m,
		instance:           instance,
		EventTargetChanged: mgr.NewEventMgr[Target]("target changed", m),
	}

	if err := module.prep(); err != nil {
		return nil, err
	}

	return module, nil
}

// migrate selects the SPN as the target if it is enabled, or reconcile would disable it.
func (r *Routing) migrate() {
	opt, err := config.GetOption(CfgOptionTargetKey)
	if err != nil {
		log.Warningf("routing: failed to read routing target: %s", err)
		return
	}
	if opt.IsSetByUser() {
		return
	}
	if !config.GetAsBool(cfgOptionEnableSPNKey, false)() {
		return
	}
	if err := config.SetConfigOption(CfgOptionTargetKey, string(TargetSPN)); err != nil {
		log.Warningf("routing: failed to migrate spn/enable to a routing target: %s", err)
		return
	}
	log.Info("routing: migrated enabled SPN to the spn routing target")
}

// migrateLockdown replaces the global spn/use, which older versions used for lockdown.
func (r *Routing) migrateLockdown() {
	lockdown, err := config.GetOption(CfgOptionLockdownKey)
	if err != nil || lockdown.IsSetByUser() {
		return
	}
	use, err := config.GetOption(cfgOptionUseSPNKey)
	if err != nil || !use.IsSetByUser() {
		return
	}
	if config.GetAsBool(cfgOptionUseSPNKey, true)() {
		return
	}
	if err := config.SetConfigOption(CfgOptionLockdownKey, false); err != nil {
		log.Warningf("routing: failed to migrate lockdown: %s", err)
		return
	}
	if err := config.SetConfigOption(cfgOptionUseSPNKey, nil); err != nil {
		log.Warningf("routing: failed to clear old global spn/use: %s", err)
		return
	}
	log.Info("routing: moved the old lockdown switch to routing/lockdown")
}

type instance interface {
	API() *api.API
	Config() *config.Config
	IntelUpdates() *updates.Updater
	SPNGroup() *mgr.ExtendedGroup
	SPNReady() bool
}
