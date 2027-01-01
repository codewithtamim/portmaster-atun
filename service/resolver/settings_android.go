//go:build android

package resolver

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"

	"github.com/safing/portmaster/base/api"
	"github.com/safing/portmaster/base/config"
)

const dnsSettingsAPIPath = "dns/settings"

// blockSecureDNSKey mirrors profile.CfgOptionPreventBypassingKey, copied to avoid importing profile.
const blockSecureDNSKey = "filter/preventBypassing"

var errUnknownDNSPreset = errors.New("unknown DNS preset")

// DNSPreset is a selectable set of nameservers.
type DNSPreset struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Nameservers []string `json:"nameservers"`
	IsDefault   bool     `json:"isDefault"`
}

// DNSSettingsSnapshot is the response of the DNS settings API endpoint.
type DNSSettingsSnapshot struct {
	Nameservers    []string    `json:"nameservers"`
	SelectedPreset string      `json:"selectedPreset"`
	UseSpnLookups  bool        `json:"useSpnLookups"`
	BlockSecureDNS bool        `json:"blockSecureDns"`
	Presets        []DNSPreset `json:"presets"`
}

type dnsSettingsBody struct {
	Preset         *string `json:"preset"`
	UseSpnLookups  *bool   `json:"useSpnLookups"`
	BlockSecureDNS *bool   `json:"blockSecureDns"`
}

// dnsPresets holds the presets, which must match the quick settings of the nameservers option.
var dnsPresets = []DNSPreset{
	{
		ID:   "cloudflare",
		Name: "Cloudflare",
		Nameservers: []string{
			"dot://cloudflare-dns.com?ip=1.1.1.2&name=Cloudflare&blockedif=zeroip",
			"dot://cloudflare-dns.com?ip=1.0.0.2&name=Cloudflare&blockedif=zeroip",
		},
		IsDefault: true,
	},
	{
		ID:   "quad9",
		Name: "Quad9",
		Nameservers: []string{
			"dot://dns.quad9.net?ip=9.9.9.9&name=Quad9&blockedif=empty",
			"dot://dns.quad9.net?ip=149.112.112.112&name=Quad9&blockedif=empty",
		},
	},
	{
		ID:   "adguard",
		Name: "AdGuard",
		Nameservers: []string{
			"dot://dns.adguard.com?ip=94.140.14.14&name=AdGuard&blockedif=zeroip",
			"dot://dns.adguard.com?ip=94.140.15.15&name=AdGuard&blockedif=zeroip",
		},
	},
	{
		ID:   "fap",
		Name: "Foundation for Applied Privacy",
		Nameservers: []string{
			"dot://dot1.applied-privacy.net?ip=146.255.56.98&name=AppliedPrivacy",
		},
	},
}

func handleDNSSettings(ar *api.Request) (interface{}, error) {
	if ar.Method == http.MethodPut || ar.Method == http.MethodPost {
		return putDNSSettings(ar)
	}
	return currentDNSSettings(), nil
}

func putDNSSettings(ar *api.Request) (interface{}, error) {
	var body dnsSettingsBody
	if len(ar.InputData) > 0 {
		if err := json.Unmarshal(ar.InputData, &body); err != nil {
			return nil, api.ErrorWithStatus(err, http.StatusBadRequest)
		}
	}

	if body.Preset != nil {
		preset, ok := presetByID(*body.Preset)
		if !ok {
			return nil, api.ErrorWithStatus(
				fmt.Errorf("%w: %q", errUnknownDNSPreset, *body.Preset),
				http.StatusBadRequest,
			)
		}
		if err := config.SetConfigOption(CfgOptionNameServersKey, preset.Nameservers); err != nil {
			return nil, err
		}
	}

	if body.UseSpnLookups != nil {
		if err := config.SetConfigOption(CfgOptionUseSPNKey, *body.UseSpnLookups); err != nil {
			return nil, err
		}
	}

	if body.BlockSecureDNS != nil {
		if err := config.SetConfigOption(blockSecureDNSKey, *body.BlockSecureDNS); err != nil {
			return nil, err
		}
	}

	return currentDNSSettings(), nil
}

func currentDNSSettings() DNSSettingsSnapshot {
	nameservers := configuredNameServers()
	if nameservers == nil {
		nameservers = []string{}
	}
	return DNSSettingsSnapshot{
		Nameservers:    nameservers,
		SelectedPreset: matchingPresetID(nameservers),
		UseSpnLookups:  useSpnLookups(),
		BlockSecureDNS: config.Concurrent.GetAsBool(blockSecureDNSKey, false)(),
		Presets:        dnsPresets,
	}
}

func matchingPresetID(nameservers []string) string {
	for _, preset := range dnsPresets {
		if slices.Equal(preset.Nameservers, nameservers) {
			return preset.ID
		}
	}
	return ""
}

func presetByID(id string) (DNSPreset, bool) {
	for _, preset := range dnsPresets {
		if preset.ID == id {
			return preset, true
		}
	}
	return DNSPreset{}, false
}

func registerDNSSettingsAPI() error {
	return api.RegisterEndpoint(api.Endpoint{
		Name:        "DNS Settings",
		Description: "GET the DNS server presets, SPN lookup flag, and secure-DNS block, PUT a preset, useSpnLookups, and/or blockSecureDns.",
		Path:        dnsSettingsAPIPath,
		Read:        api.PermitUser,
		ReadMethod:  http.MethodGet,
		Write:       api.PermitUser,
		WriteMethod: http.MethodPut,
		StructFunc:  handleDNSSettings,
	})
}
