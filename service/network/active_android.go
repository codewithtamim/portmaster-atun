//go:build android

package network

import (
	"sync/atomic"
	"time"

	"github.com/safing/portmaster/service/network/packet"
	"github.com/safing/portmaster/service/process"
)

// flowAlive replaces the socket tables of the kernel, which Android hides from apps.
var flowAlive atomic.Pointer[func(id string) bool]

// SetFlowAlive sets the function that reports whether a connection has an open flow.
func SetFlowAlive(fn func(id string) bool) {
	flowAlive.Store(&fn)
}

func connectionStillActive(conn *Connection, _ time.Time) bool {
	return conn.FlowIsOpen()
}

// FlowIsOpen returns whether there is an open flow with the ID of the connection.
// This may be a new flow that reuses the ID of an ended connection.
func (conn *Connection) FlowIsOpen() bool {
	fn := flowAlive.Load()
	return fn != nil && (*fn)(conn.ID)
}

// ConnectionStillOpen returns whether the connection exists and has not ended.
func ConnectionStillOpen(connID string) bool {
	conn, ok := GetConnection(connID)
	if !ok {
		return false
	}

	conn.Lock()
	defer conn.Unlock()

	return conn.Ended == 0
}

// reopenReused clears the end of a connection if a new flow reuses its ID, as it
// would otherwise be deleted while the flow is still open.
func reopenReused(conn *Connection) {
	// The flow belongs to a new connection if this one was forgotten.
	if conn.Meta().IsDeleted() {
		return
	}
	if conn.Ended == 0 || conn.Type != IPConnection || isRefused(conn) || !conn.FlowIsOpen() {
		return
	}
	switch conn.IPProtocol { //nolint:exhaustive
	case packet.TCP, packet.UDP:
		conn.Ended = 0
		conn.Save()
	}
}

// PrepareReused checks who owns a new flow that reuses the ID of a connection. The
// connection is continued for the same app and forgotten for any other.
func PrepareReused(pkt packet.Packet) {
	conn, ok := GetConnection(pkt.GetConnectionID())
	if !ok || !conn.DataIsComplete() {
		return
	}
	switch conn.IPProtocol { //nolint:exhaustive
	case packet.TCP, packet.UDP:
	default:
		return
	}

	// Do not lock the connection during the lookup, as it calls into the app.
	_, _, _ = process.GetPidOfConnection(pkt.Ctx(), pkt.Info())

	conn.Lock()
	defer conn.Unlock()

	switch {
	case conn.Meta().IsDeleted():
	case sameUID(conn.UID, pkt.Info().UID):
		reopenReused(conn)
	default:
		if conn.Ended == 0 {
			conn.Ended = time.Now().Unix()
			conn.StopFirewallHandler()
			conn.Save()
		}
		conn.Forget()
	}
}

func sameUID(a, b *int) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// Forget removes an ended connection from the internal state without pushing an
// update. The caller must hold the lock of the connection.
func (conn *Connection) Forget() {
	conns.delete(conn)
	conn.Meta().Delete()
}
