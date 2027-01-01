//go:build !android

package resolver

import "context"

func (tr *TCPResolver) getSharedResolverConn(ctx context.Context) (*tcpResolverConn, error) {
	return tr.getOrCreateResolverConn(ctx)
}

type lastReadTime struct{}

func (*lastReadTime) update() {}

func (tr *TCPResolver) tcpReplyTimedOut(*tcpResolverConn) {}

func (tr *TCPResolver) retryClosedConn(context.Context, *Query) (*RRCache, error) {
	return nil, ErrFailure
}
