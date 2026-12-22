//go:build android

package firewall

import (
	"os"

	"github.com/safing/portmaster/service/network"
)

var ownUID = os.Getuid()

func preAuthOwnerMatches(conn *network.Connection) bool {
	// Another app can use a pre-authenticated port at the same time on another address.
	return conn.UID != nil && *conn.UID == ownUID
}
