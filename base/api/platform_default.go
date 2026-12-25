//go:build !android

package api

import "net/http"

// devModeGrantsAccess returns whether Development Mode bypasses authentication.
func devModeGrantsAccess() bool {
	return true
}

func platformListenAddress(configured string) string {
	return configured
}

func platformAPIKey(string) (*AuthToken, bool) {
	return nil, false
}

// DebugReadPermission returns the read permission for endpoints that expose
// debugging and status data.
func DebugReadPermission() Permission {
	return PermitAnyone
}

// AppAuthPermission returns the permission needed to request an API key.
func AppAuthPermission() Permission {
	return PermitAnyone
}

func platformHandler(next http.Handler, _ string) http.Handler {
	return next
}

func platformListenAndServe(server *http.Server) error {
	return server.ListenAndServe()
}

// keyPrefix returns the first four bytes of the key for logging.
func keyPrefix(key string) string {
	return key[:4]
}
