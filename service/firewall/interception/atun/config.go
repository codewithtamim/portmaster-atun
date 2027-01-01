//go:build android

package atun

import (
	"fmt"
	"net/netip"
	"strings"
	"sync"
)

const defaultMTU = 1500

// These must match the VpnService of the app.
const (
	defaultTunAddr     = "100.127.247.245"
	defaultTunAddr6    = "fd00:9:9:9::1"
	defaultFakeDNSAddr = "10.111.222.3"
)

// TunConfig describes the TUN interface established by the VpnService.
type TunConfig struct {
	// FD is borrowed: the app keeps and closes it, Open uses a duplicate.
	FD   int
	MTU  uint32
	Addr netip.Addr
	// FakeDNS is announced to apps as DNS server and answered by atun.
	// but we also intercept all the port 53 DNS traffic our TUN receives
	FakeDNS netip.Addr
	Addr6   netip.Addr
}

// NewTunConfig validates the parameters and replaces empty ones with the defaults.
func NewTunConfig(fd, mtu int, tunAddr, fakeDNS string) (TunConfig, error) {
	if fd < 0 {
		return TunConfig{}, fmt.Errorf("%w: %d", ErrInvalidFD, fd)
	}
	if mtu < 0 || mtu > 65535 {
		return TunConfig{}, fmt.Errorf("%w: %d", ErrInvalidMTU, mtu)
	}
	if mtu == 0 {
		mtu = defaultMTU
	}

	addr, err := parseIPv4Addr(orDefault(tunAddr, defaultTunAddr), ErrInvalidTunAddr)
	if err != nil {
		return TunConfig{}, err
	}
	dns, err := parseIPv4Addr(orDefault(fakeDNS, defaultFakeDNSAddr), ErrInvalidDNSAddr)
	if err != nil {
		return TunConfig{}, err
	}

	return TunConfig{
		FD:      fd,
		MTU:     uint32(mtu),
		Addr:    addr,
		FakeDNS: dns,
		Addr6:   netip.MustParseAddr(defaultTunAddr6),
	}, nil
}

// WithAddr6 returns cfg with the given IPv6 address, unless it is empty.
func (cfg TunConfig) WithAddr6(raw string) (TunConfig, error) {
	if strings.TrimSpace(raw) == "" {
		return cfg, nil
	}
	addr, err := netip.ParseAddr(strings.TrimSpace(raw))
	if err != nil {
		return TunConfig{}, fmt.Errorf("%w %q: %w", ErrInvalidTunAddr, raw, err)
	}
	if !addr.Is6() || addr.Is4In6() {
		return TunConfig{}, fmt.Errorf("%w %q: not IPv6", ErrInvalidTunAddr, raw)
	}
	cfg.Addr6 = addr
	return cfg, nil
}

func orDefault(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

func parseIPv4Addr(raw string, invalid error) (netip.Addr, error) {
	addr, err := netip.ParseAddr(strings.TrimSpace(raw))
	if err != nil {
		return netip.Addr{}, fmt.Errorf("%w %q: %w", invalid, raw, err)
	}
	addr = addr.Unmap()
	if !addr.Is4() {
		return netip.Addr{}, fmt.Errorf("%w %q: not IPv4", invalid, raw)
	}
	return addr, nil
}

var (
	tunConfigLock sync.Mutex
	tunConfig     *TunConfig
)

// SetTunConfig sets the TUN config used by the next Open.
func SetTunConfig(cfg TunConfig) {
	tunConfigLock.Lock()
	defer tunConfigLock.Unlock()
	tunConfig = &cfg
}

// ClearTunConfig prevents a later Open from using an fd number that was closed and reused.
func ClearTunConfig() {
	tunConfigLock.Lock()
	defer tunConfigLock.Unlock()
	tunConfig = nil
}

// CurrentTunConfig returns the current TUN config, if there is one.
func CurrentTunConfig() (TunConfig, bool) {
	tunConfigLock.Lock()
	defer tunConfigLock.Unlock()
	if tunConfig == nil {
		return TunConfig{}, false
	}
	return *tunConfig, true
}
