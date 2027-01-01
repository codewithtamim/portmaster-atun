//go:build android

package resolver

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/safing/portmaster/base/log"
)

type sharedDial struct {
	done chan struct{}
	err  error
}

var sharedDials sync.Map // *TCPResolver -> *sharedDial in progress

// getSharedResolverConn lets only one query at a time connect to the resolver, as a
// burst of dials through the SPN would time out.
func (tr *TCPResolver) getSharedResolverConn(ctx context.Context) (*tcpResolverConn, error) {
	for !tr.connected() {
		value, inProgress := sharedDials.LoadOrStore(tr, &sharedDial{done: make(chan struct{})})
		dial := value.(*sharedDial) //nolint:forcetypeassert // Always a *sharedDial.
		if !inProgress {
			return dial.run(ctx, tr)
		}

		select {
		case <-dial.done:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		if dial.err != nil {
			return nil, dial.err
		}
	}
	return tr.getRoutedResolverConn(ctx)
}

func (tr *TCPResolver) connected() bool {
	tr.Lock()
	defer tr.Unlock()
	return tr.resolverConn != nil && tr.resolverConn.abandoned.IsNotSet()
}

func (sd *sharedDial) run(ctx context.Context, tr *TCPResolver) (*tcpResolverConn, error) {
	defer func() {
		sharedDials.Delete(tr)
		close(sd.done)
	}()

	conn, err := tr.getRoutedResolverConn(ctx)
	// Only share errors that were not caused by the end of this query.
	if ctx.Err() == nil {
		sd.err = err
	}
	return conn, err
}

func (tr *TCPResolver) getRoutedResolverConn(ctx context.Context) (*tcpResolverConn, error) {
	state := currentRouteState()
	conn, err := tr.getOrCreateResolverConn(ctx)
	if err == nil && currentRouteState() != state {
		// A route change misses connections that are still being dialed.
		tr.ForceReconnect(ctx)
	}
	return conn, err
}

type lastReadTime struct {
	atomic.Pointer[time.Time]
}

func (t *lastReadTime) update() {
	now := time.Now()
	t.Store(&now)
}

// tcpReplyTimedOut closes the connection if nothing was read from it while the query
// waited, as it can go silent without an error when the network changes.
func (tr *TCPResolver) tcpReplyTimedOut(trc *tcpResolverConn) {
	if last := trc.lastRead.Load(); last != nil && time.Since(*last) < defaultRequestTimeout {
		return
	}
	if trc.abandoned.SetToIf(false, true) {
		log.Warningf(
			"resolver: no reply from %s within %s, reconnecting",
			tr.resolver.Info.DescriptiveName(),
			defaultRequestTimeout,
		)
	}
	// Also close already abandoned connections, as nothing else would.
	_ = trc.conn.Close()
}

type retriedQueryKey struct{}

// retryClosedConn repeats a query once, as servers may close an idle connection just as it is sent.
func (tr *TCPResolver) retryClosedConn(ctx context.Context, q *Query) (*RRCache, error) {
	if ctx.Value(retriedQueryKey{}) != nil || ctx.Err() != nil || module.mgr.IsDone() {
		return nil, ErrFailure
	}
	return tr.Query(context.WithValue(ctx, retriedQueryKey{}, true), q)
}
