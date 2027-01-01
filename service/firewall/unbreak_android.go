//go:build android

package firewall

import (
	"github.com/safing/portmaster/base/log"
	"github.com/safing/portmaster/service/intel/filterlists"
	"github.com/safing/portmaster/service/network"
)

// securityCategoryIDs does not include "BAD", as it also holds trackers.
var securityCategoryIDs = []string{"MAL", "DECEP"}

func unbreakMayLift(conn *network.Connection) bool {
	if conn.Entity == nil || len(conn.Entity.BlockedByLists) == 0 {
		return true
	}
	if !blockedByAny(conn.Entity.BlockedByLists, filterlists.GetUnbreakFilterListIDs()) {
		return true
	}
	// The "unbreak" list must not override malware and deception lists.
	security, err := filterlists.ResolveSecurityListIDs(securityCategoryIDs)
	if err != nil {
		log.Warningf("filter: failed to resolve security filter lists: %s", err)
		return false
	}
	return !blockedByAny(conn.Entity.BlockedByLists, security)
}

func blockedByAny(blocked, ids []string) bool {
	for _, b := range blocked {
		for _, id := range ids {
			if b == id {
				return true
			}
		}
	}
	return false
}
