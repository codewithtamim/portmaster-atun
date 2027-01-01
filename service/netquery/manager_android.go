//go:build android

package netquery

import (
	"net"

	"github.com/safing/portmaster/service/network"
)

// storedRemoteIP returns an empty string for a missing IP instead of "<nil>".
func storedRemoteIP(ip net.IP) string {
	if len(ip) == 0 {
		return ""
	}
	return ip.String()
}

// addPlatformExtraData adds the UID of the app, as Android apps have no usable PID.
func addPlatformExtraData(extraData map[string]interface{}, conn *network.Connection) {
	if conn.ProcessContext.UID != nil {
		extraData["uid"] = *conn.ProcessContext.UID
	}
}
