//go:build android

package netenv

import "net"

func selectPhysicalDefaultInterfaces() (*net.Interface, *net.Interface, error) {
	return nil, nil, errNoPhysicalDefaultInterface
}
