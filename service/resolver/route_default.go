//go:build !android

package resolver

import (
	"context"
	"net"
	"net/http"
)

func routeResolverDialer(d *net.Dialer) *net.Dialer {
	return d
}

func routeResolverTransport(tr *http.Transport) http.RoundTripper {
	return tr
}

func reconnectOnRouteChange() {}

func queryResolver(ctx context.Context, q *Query, resolver *Resolver) (*RRCache, error) {
	return resolver.Conn.Query(ctx, q)
}
