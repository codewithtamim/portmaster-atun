//go:build android

package firewall

import (
	"net/http"

	"github.com/safing/portmaster/base/api"
)

// apiAuthenticator grants nothing, as Android does not tell us which app sent a
// local request. The UI uses the key from api.SetProcessAPIKey instead.
func apiAuthenticator(_ *http.Request, _ *http.Server) (*api.AuthToken, error) {
	return nil, nil
}
