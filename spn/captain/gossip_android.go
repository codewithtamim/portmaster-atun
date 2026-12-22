//go:build android

package captain

func gossipOpFor(craneID string) *GossipOp {
	gossipOpsLock.RLock()
	defer gossipOpsLock.RUnlock()
	return gossipOps[craneID]
}
