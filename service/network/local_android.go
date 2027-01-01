//go:build android

package network

func skipLocalNetworkSave(conn *Connection) bool {
	if conn.Type == DNSRequest || conn.Entity == nil || conn.Entity.Port == 53 {
		return false
	}
	return conn.Entity.IPScope.IsLAN() || conn.Entity.IPScope.IsLocalhost()
}

func neverSaved(conn *Connection) bool {
	// Pushing the deletion would make netquery save the connection.
	return !conn.KeyIsSet()
}
