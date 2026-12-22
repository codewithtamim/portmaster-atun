//go:build android

package crew

// releaseAbandonedTunnel closes the app connection if the tunnel fails before the
// connect op takes ownership of it.
func releaseAbandonedTunnel(t *Tunnel) {
	if t == nil || t.conn == nil {
		return
	}
	_ = t.conn.Close()
}
