//go:build android

package resolver

import "github.com/safing/portmaster/base/config"

var (
	CfgOptionUseSPNKey   = "dns/useSPN"
	useSpnLookups        config.BoolOption
	cfgOptionUseSPNOrder = 6
)

func registerPlatformDNSConfig() error {
	err := config.Register(&config.Option{
		Name:           "Send DNS Lookups Through SPN",
		Key:            CfgOptionUseSPNKey,
		Description:    "When your route is SPN, send DNS lookups through it so the DNS server sees an SPN address instead of yours. Turn off to send lookups directly. Slightly faster, less private.",
		OptType:        config.OptTypeBool,
		ExpertiseLevel: config.ExpertiseLevelUser,
		ReleaseLevel:   config.ReleaseLevelStable,
		DefaultValue:   true,
		Annotations: config.Annotations{
			config.DisplayOrderAnnotation: cfgOptionUseSPNOrder,
			config.CategoryAnnotation:     "Servers",
		},
	})
	if err != nil {
		return err
	}
	useSpnLookups = config.Concurrent.GetAsBool(CfgOptionUseSPNKey, true)

	return registerDNSSettingsAPI()
}
