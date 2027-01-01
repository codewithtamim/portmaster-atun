//go:build android

package api

import (
	"crypto/subtle"
	"net"
	"net/http"
	"strings"
	"sync/atomic"

	"github.com/safing/portmaster/base/log"
)

// devModeGrantsAccess returns whether Development Mode bypasses authentication.
// Every installed app can reach the loopback API, so it never does on Android.
func devModeGrantsAccess() bool {
	return false
}

// platformListenAddress ignores the configured address and lets the system pick
// a free loopback port, as another app could already hold a fixed one.
func platformListenAddress(_ string) string {
	return "127.0.0.1:0"
}

// processAPIKey is the API key of the app UI. It is only held in memory, so
// that it cannot leak through a settings export.
var processAPIKey atomic.Pointer[string]

var processAPIToken = AuthToken{Read: PermitAdmin, Write: PermitAdmin}

// SetProcessAPIKey sets the in-memory admin API key of the app UI. An empty key disables it.
func SetProcessAPIKey(key string) {
	if key == "" {
		processAPIKey.Store(nil)
		return
	}
	processAPIKey.Store(&key)
}

// platformAPIKey returns the token for the given key, if it is the process API key.
func platformAPIKey(key string) (*AuthToken, bool) {
	want := processAPIKey.Load()
	if want == nil || subtle.ConstantTimeCompare([]byte(key), []byte(*want)) != 1 {
		return nil, false
	}
	// Return a copy to protect the shared token from changes by the caller.
	token := processAPIToken
	return &token, true
}

// DebugReadPermission returns the read permission for endpoints that expose
// debugging and status data. On Android, every installed app can reach the API.
func DebugReadPermission() Permission {
	return PermitUser
}

// AppAuthPermission returns the permission needed to request an API key. On
// Android nothing shows the user prompt, so apps cannot request keys.
func AppAuthPermission() Permission {
	return PermitUser
}

var listenAddress atomic.Pointer[string]

// ListenAddress returns the address the API listens on, or an empty string while
// it does not listen.
func ListenAddress() string {
	if address := listenAddress.Load(); address != nil {
		return *address
	}
	return ""
}

func platformListenAndServe(server *http.Server) error {
	ln, err := net.Listen("tcp", server.Addr)
	if err != nil {
		return err
	}
	address := ln.Addr().String()
	log.Infof("api: listening on %s", address)
	listenAddress.Store(&address)
	defer listenAddress.Store(nil)
	return server.Serve(ln)
}

// platformHandler wraps the main handler and rejects requests with a foreign
// Host header in order to prevent DNS rebinding attacks from the browser.
func platformHandler(next http.Handler, _ string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Bridged requests are created internally and have no real Host.
		if r.RemoteAddr != endpointBridgeRemoteAddress && !hostAllowed(allowedHosts(ListenAddress()), r.Host) {
			log.Warningf("api: denied request from %s: invalid Host %q", r.RemoteAddr, r.Host)
			http.Error(w, "Invalid Host.", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func allowedHosts(listenAddress string) []string {
	host, port, err := net.SplitHostPort(listenAddress)
	if err != nil || port == "" {
		return nil
	}
	hosts := []string{
		net.JoinHostPort("127.0.0.1", port),
		net.JoinHostPort("localhost", port),
		net.JoinHostPort("::1", port),
	}
	if host != "" {
		hosts = append(hosts, net.JoinHostPort(host, port))
	}
	return hosts
}

func hostAllowed(allowed []string, host string) bool {
	for _, a := range allowed {
		if strings.EqualFold(a, host) {
			return true
		}
	}
	return false
}

// keyPrefix returns the first four bytes of the key for logging.
func keyPrefix(key string) string {
	if len(key) < 4 {
		return key
	}
	return key[:4]
}
