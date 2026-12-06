//go:build !android

package captain

// watchAccountChanges keeps the upstream behavior: the periodic check notices
// an account change.
func watchAccountChanges() {}
