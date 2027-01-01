//go:build android

package geoip

import (
	"net"
	"os"

	"github.com/oschwald/maxminddb-golang"
)

// getReader does not wait for a missing database, as GeoIP is downloaded on demand
// and every new connection would wait for the full timeout.
func getReader(ip net.IP) *maxminddb.Reader {
	isV6 := ip.To4() == nil
	if reader := worker.GetReader(isV6, false); reader != nil {
		return reader
	}
	return worker.GetReader(isV6, databaseInstalled(isV6))
}

// Available returns whether the GeoIP database for ip is loaded or installed.
func Available(ip net.IP) bool {
	isV6 := ip.To4() == nil
	return worker.GetReader(isV6, false) != nil || databaseInstalled(isV6)
}

// AllAvailable returns whether the GeoIP databases for IPv4 and IPv6 are available.
func AllAvailable() bool {
	return Available(net.IPv4zero) && Available(net.IPv6zero)
}

func databaseInstalled(v6 bool) bool {
	name := v4MMDBResource
	if v6 {
		name = v6MMDBResource
	}
	artifact, err := module.instance.IntelUpdates().GetFile(name)
	if err != nil {
		return false
	}
	_, err = os.Stat(artifact.Path())
	return err == nil
}
