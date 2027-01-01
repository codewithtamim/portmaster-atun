package captain

type homeGossipPlan int

const (
	// gossipWait waits for the query to complete before continuing.
	gossipWait homeGossipPlan = iota
	// gossipSkip does not query, as the map is current.
	gossipSkip
	// gossipLater queries in the background after authenticating.
	gossipLater
)
