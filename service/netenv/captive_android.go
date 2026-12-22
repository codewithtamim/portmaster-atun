//go:build android

package netenv

import (
	"net/url"
	"strings"

	"github.com/safing/portmaster/base/api"
)

// ApplyAndroidCaptive applies the captive portal state reported by Android to the online status.
func ApplyAndroidCaptive(active bool, portalURL string) {
	// The app reports the state before and while the module is created.
	if module == nil || parsedPortalTestURL == nil {
		return
	}
	if !active {
		if GetOnlineStatus() == StatusPortal {
			updateOnlineStatus(StatusUnknown, nil, "android captive portal cleared")
			TriggerOnlineStatusInvestigation()
			return
		}
		setCaptivePortal(nil)
		return
	}
	next := androidPortalURL(portalURL)
	current := GetCaptivePortal()
	if GetOnlineStatus() == StatusPortal && current.URL == next.String() {
		return
	}
	// Clear the portal first, as setCaptivePortal keeps an existing URL.
	setCaptivePortal(nil)
	updateOnlineStatus(StatusPortal, next, "android reported captive portal")
}

func androidPortalURL(raw string) *url.URL {
	raw = strings.TrimSpace(raw)
	if raw != "" {
		if parsed, err := url.Parse(raw); err == nil && parsed.Hostname() != "" {
			return parsed
		}
	}
	return parsedPortalTestURL
}

// CaptivePortalAPI is the response of the captive portal API endpoint.
type CaptivePortalAPI struct {
	Active bool   `json:"active"`
	URL    string `json:"url"`
}

// CaptivePortalStatus returns whether the device is behind a captive portal and the sign-in URL, if known.
func CaptivePortalStatus() CaptivePortalAPI {
	portal := GetCaptivePortal()
	portalURL := portal.URL
	// The test URL is only a placeholder and has no sign-in page.
	if portalURL == PortalTestURL {
		portalURL = ""
	}
	return CaptivePortalAPI{
		Active: GetOnlineStatus() == StatusPortal,
		URL:    portalURL,
	}
}

func registerCaptivePortalAPI() error {
	return api.RegisterEndpoint(api.Endpoint{
		Name:        "Get Captive Portal",
		Description: "Returns whether the device is on a captive portal and the sign-in URL.",
		Path:        "network/captive",
		Read:        api.PermitUser,
		StructFunc: func(_ *api.Request) (i interface{}, err error) {
			return CaptivePortalStatus(), nil
		},
	})
}
