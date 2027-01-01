//go:build android

package access

import (
	"encoding/json"
	"net/http"

	"github.com/safing/portmaster/base/api"
	"github.com/safing/portmaster/base/log"
	"github.com/safing/portmaster/spn/access/account"
)

type loginJSONBody struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// platformLoginCredentials gets the credentials from the JSON request body, as
// the Android UI uses the Authorization header for its API token.
func platformLoginCredentials(r *http.Request) (username, password string) {
	ar := api.GetAPIRequest(r)
	if ar == nil || len(ar.InputData) == 0 {
		return "", ""
	}

	var body loginJSONBody
	if err := json.Unmarshal(ar.InputData, &body); err != nil {
		log.Debugf("spn/access: failed to parse SPN login body: %s", err)
		return "", ""
	}

	return body.Username, body.Password
}

// logoutDisablesSPN returns false, as the SPN stays the routing target after a
// logout. Otherwise, traffic would silently go out directly.
func logoutDisablesSPN() bool {
	return false
}

func init() {
	// The user selects the routing target on Android, so a login must not
	// switch it to the SPN.
	EnableAfterLogin = false
}

// profileRefreshError adds the status code to device errors, so that the UI can
// tell them apart.
func profileRefreshError(err error, code int) error {
	switch code {
	case account.StatusReachedDeviceLimit, account.StatusDeviceInactive:
		return api.ErrorWithStatus(err, code)
	default:
		return err
	}
}

// redactLogin hides the username and device name in the log, as logcat is
// included in Android bug reports.
func redactLogin(string) string {
	return "[redacted]"
}
