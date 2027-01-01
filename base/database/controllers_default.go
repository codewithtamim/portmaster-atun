//go:build !android

package database

// TODO: Concurrent first calls to getController open the storage twice.
func startedWhileWaiting(string) (*Controller, bool) { return nil, false }
