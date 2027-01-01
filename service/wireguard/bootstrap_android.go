//go:build android

package wireguard

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"time"

	"github.com/miekg/dns"

	"github.com/safing/portmaster/base/config"
	"github.com/safing/portmaster/base/utils/aprotect"
	"github.com/safing/portmaster/service/resolver"
)

// bootstrapServerTimeout leaves time to try another server if the first one is down.
const bootstrapServerTimeout = 2 * time.Second

const maxDoHResponse = 64 << 10

var errNoBootstrapServer = errors.New("wireguard: no configured nameserver has an IP address")

type bootstrapServer struct {
	// kind is "udp", "tcp", "tls" or "https".
	kind       string
	addr       netip.AddrPort
	serverName string
	path       string
}

// lookupProtected queries the configured nameservers on protected sockets, as
// lockdown blocks the queries of the resolver until the tunnel is up.
func lookupProtected(ctx context.Context, host string) ([]net.IP, error) {
	lastErr := errNoBootstrapServer
	for _, raw := range config.Concurrent.GetAsStringArray(resolver.CfgOptionNameServersKey, nil)() {
		server, ok := parseBootstrapServer(raw)
		if !ok {
			continue
		}
		ips, err := queryServer(ctx, server, host)
		if err == nil {
			return ips, nil
		}
		lastErr = fmt.Errorf("%s %s: %w", server.kind, server.addr, err)
		if ctx.Err() != nil {
			break
		}
	}
	return nil, lastErr
}

// parseBootstrapServer rejects servers without an IP address, as they need a lookup themselves.
func parseBootstrapServer(raw string) (bootstrapServer, bool) {
	u, err := url.Parse(raw)
	if err != nil {
		return bootstrapServer{}, false
	}

	var server bootstrapServer
	var port uint16
	switch u.Scheme {
	case "dns":
		server.kind, port = "udp", 53
	case "tcp":
		server.kind, port = "tcp", 53
	case "dot", "tls":
		server.kind, port = "tls", 853
	case "doh", "https":
		server.kind, port = "https", 443
	default:
		return bootstrapServer{}, false
	}
	if p := u.Port(); p != "" {
		parsed, err := strconv.ParseUint(p, 10, 16)
		if err != nil || parsed == 0 {
			return bootstrapServer{}, false
		}
		port = uint16(parsed)
	}

	query := u.Query()
	host := u.Hostname()
	ip, err := netip.ParseAddr(host)
	switch {
	case err == nil:
		server.serverName = query.Get("verify")
	case server.kind == "tls" || server.kind == "https":
		ip, err = netip.ParseAddr(query.Get("ip"))
		if err != nil {
			return bootstrapServer{}, false
		}
		server.serverName = host
	default:
		return bootstrapServer{}, false
	}
	if (server.kind == "tls" || server.kind == "https") && server.serverName == "" {
		return bootstrapServer{}, false
	}

	server.addr = netip.AddrPortFrom(ip.Unmap(), port)
	server.path = u.Path
	return server, true
}

func queryServer(ctx context.Context, server bootstrapServer, host string) ([]net.IP, error) {
	ctx, cancel := context.WithTimeout(ctx, bootstrapServerTimeout)
	defer cancel()

	lastErr := fmt.Errorf("no address for %s", host)
	for _, qtype := range []uint16{dns.TypeA, dns.TypeAAAA} {
		msg := new(dns.Msg)
		msg.SetQuestion(dns.Fqdn(host), qtype)

		reply, err := exchange(ctx, server, msg)
		if err != nil {
			lastErr = err
			continue
		}
		if reply.Rcode != dns.RcodeSuccess {
			lastErr = fmt.Errorf("rcode %s", dns.RcodeToString[reply.Rcode])
			continue
		}
		if ips := answerIPs(reply); len(ips) > 0 {
			return ips, nil
		}
	}
	return nil, lastErr
}

func exchange(ctx context.Context, server bootstrapServer, msg *dns.Msg) (*dns.Msg, error) {
	if server.kind == "https" {
		return exchangeDoH(ctx, server, msg)
	}

	client := &dns.Client{Net: server.kind, Dialer: aprotect.NewDialer()}
	if server.kind == "tls" {
		client.Net = "tcp-tls"
		client.TLSConfig = &tls.Config{ServerName: server.serverName, MinVersion: tls.VersionTLS12}
	}
	reply, _, err := client.ExchangeContext(ctx, msg, server.addr.String())
	return reply, err
}

func exchangeDoH(ctx context.Context, server bootstrapServer, msg *dns.Msg) (*dns.Msg, error) {
	body, err := msg.Pack()
	if err != nil {
		return nil, err
	}

	dialer := aprotect.NewDialer()
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, network, server.addr.String())
		},
		TLSClientConfig:   &tls.Config{ServerName: server.serverName, MinVersion: tls.VersionTLS12},
		ForceAttemptHTTP2: true,
		DisableKeepAlives: true,
	}
	defer transport.CloseIdleConnections()

	path := server.path
	if path == "" {
		path = "/dns-query"
	}
	target := url.URL{Scheme: "https", Host: server.serverName, Path: path}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target.String(), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/dns-message")
	req.Header.Set("Accept", "application/dns-message")

	resp, err := (&http.Client{Transport: transport}).Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("doh status %s", resp.Status)
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxDoHResponse))
	if err != nil {
		return nil, err
	}
	reply := new(dns.Msg)
	if err := reply.Unpack(raw); err != nil {
		return nil, err
	}
	return reply, nil
}

func answerIPs(reply *dns.Msg) []net.IP {
	var ips []net.IP
	for _, rr := range reply.Answer {
		var ip net.IP
		switch rec := rr.(type) {
		case *dns.A:
			ip = rec.A
		case *dns.AAAA:
			ip = rec.AAAA
		default:
			continue
		}
		// Blocking resolvers answer with 0.0.0.0 or ::.
		if !ip.IsUnspecified() {
			ips = append(ips, ip)
		}
	}
	return ips
}
