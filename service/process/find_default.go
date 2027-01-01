//go:build !android

package process

import (
	"context"

	"github.com/safing/portmaster/service/network/packet"
	"github.com/safing/portmaster/service/network/state"
)

func lookupConnectionOwner(_ context.Context, pktInfo *packet.Info, fastSearch bool) (pid int, connInbound bool, err error) {
	return state.Lookup(pktInfo, fastSearch)
}

func getProcessWithProfileByOwner(ctx context.Context, pktInfo *packet.Info) (*Process, error) {
	return GetProcessWithProfile(ctx, pktInfo.PID)
}
