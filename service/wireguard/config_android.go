//go:build android

package wireguard

import (
	"github.com/safing/portmaster/base/config"
	"github.com/safing/portmaster/base/log"
)

// CfgOptionConfigSelectedKey holds whether the app has a WireGuard config selected.
// Profiles are not saved, so this blocks traffic after a restart until there is one.
const CfgOptionConfigSelectedKey = "wireguard/configSelected"

var configSelected config.BoolOption

func registerConfig() error {
	err := config.Register(&config.Option{
		Name:           "WireGuard Config Selected",
		Key:            CfgOptionConfigSelectedKey,
		Description:    "Set by the app while a WireGuard config is selected. Not a user setting.",
		OptType:        config.OptTypeBool,
		ExpertiseLevel: config.ExpertiseLevelDeveloper,
		DefaultValue:   false,
	})
	if err != nil {
		return err
	}
	configSelected = config.Concurrent.GetAsBool(CfgOptionConfigSelectedKey, false)
	return nil
}

// ConfigSelected returns whether the app has a WireGuard config selected.
func ConfigSelected() bool {
	return configSelected != nil && configSelected()
}

// WantsTunnel returns whether the WireGuard target should carry traffic. If no
// config was ever selected, traffic goes out directly.
func WantsTunnel() bool {
	return Status().Profile.Name != "" || ConfigSelected()
}

// setConfigSelected skips unchanged values, as every write saves the config.
func setConfigSelected(selected bool) {
	if configSelected == nil || configSelected() == selected {
		return
	}
	var value any = true
	if !selected {
		value = nil
	}
	if err := config.SetConfigOption(CfgOptionConfigSelectedKey, value); err != nil {
		log.Warningf("wireguard: failed to save config selection: %s", err)
	}
}
