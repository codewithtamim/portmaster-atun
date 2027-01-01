//go:build !android

package captain

func uplinkChanged() <-chan struct{} { return nil }

func ackUplinkChanged() {}

func ackNetworkReturned() {}
