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

// platformListenAddress returns the address to listen on. Only loopback
// addresses are used, as others would expose the API to the local network.
func platformListenAddress(configured string) string {
	if isLoopbackAddress(configured) {
		return configured
	}
	fallback := defaultListenAddress
	if !isLoopbackAddress(fallback) {
		// An empty default would listen on every interface.
		fallback = "127.0.0.1:3008"
	}

	log.Warningf("api: ignoring non-loopback listen address %q, using %s", configured, fallback)
	return fallback
}

func isLoopbackAddress(address string) bool {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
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

// platformHandler wraps the main handler and rejects requests with a foreign
// Host header in order to prevent DNS rebinding attacks from the browser.
func platformHandler(next http.Handler, listenAddress string) http.Handler {
	allowed := allowedHosts(listenAddress)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Bridged requests are created internally and have no real Host.
		if r.RemoteAddr != endpointBridgeRemoteAddress && !hostAllowed(allowed, r.Host) {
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
