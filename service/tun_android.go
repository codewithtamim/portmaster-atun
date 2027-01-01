//go:build android

package service

import (
	"sync"

	"github.com/safing/portmaster/service/firewall/interception/atun"
	"github.com/safing/portmaster/spn/access"
)

// tunLock serializes starting and stopping of interception.
var tunLock sync.Mutex

// StartTun starts interception on the TUN established by VpnService.
func (i *Instance) StartTun(fd, mtu int, tunAddr, fakeDNS, tunAddr6 string) error {
	tunLock.Lock()
	defer tunLock.Unlock()

	cfg, err := atun.NewTunConfig(fd, mtu, tunAddr, fakeDNS)
	if err != nil {
		return err
	}
	cfg, err = cfg.WithAddr6(tunAddr6)
	if err != nil {
		return err
	}

	// Restart if the TUN changed, as starting a running group does nothing.
	if atun.Running() {
		if current, ok := atun.CurrentTunConfig(); ok && current == cfg {
			return nil
		}
		if err := i.serviceGroupInterception.Stop(); err != nil {
			return err
		}
	}

	atun.SetTunConfig(cfg)
	if err := i.serviceGroupInterception.Start(); err != nil {
		return err
	}
	access.SetTunnelUp(true)
	i.wireguard.SetTunnelUp(true)
	return nil
}

// StopTun stops interception.
func (i *Instance) StopTun() error {
	tunLock.Lock()
	defer tunLock.Unlock()

	return i.stopTunLocked()
}

// stopTunLocked stops interception. The caller must hold tunLock.
func (i *Instance) stopTunLocked() error {
	access.SetTunnelUp(false)
	i.wireguard.SetTunnelUp(false)
	err := i.serviceGroupInterception.Stop()
	// Clear the config, as the fd number may be reused after Java closes it.
	atun.ClearTunConfig()
	return err
}
