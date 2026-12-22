//go:build !android

package access

import "net/http"

func platformLoginCredentials(*http.Request) (username, password string) {
	return "", ""
}

func logoutDisablesSPN() bool {
	return true
}

func profileRefreshError(err error, _ int) error {
	return err
}

func redactLogin(s string) string {
	return s
}
