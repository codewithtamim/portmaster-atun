//go:build !android

package network

func endRefused(*Connection) {}

func skipRepeatedBlock(*Connection) bool { return false }
