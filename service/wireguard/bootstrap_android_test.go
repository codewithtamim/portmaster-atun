//go:build android

package wireguard

import (
	"net/netip"
	"slices"
	"testing"

	"github.com/miekg/dns"
)

func TestParseBootstrapServer(t *testing.T) {
	t.Parallel()

	tests := []struct {
		url  string
		ok   bool
		want bootstrapServer
	}{
		{
			url:  "dot://cloudflare-dns.com?ip=1.1.1.2&name=Cloudflare&blockedif=zeroip",
			ok:   true,
			want: bootstrapServer{kind: "tls", addr: netip.MustParseAddrPort("1.1.1.2:853"), serverName: "cloudflare-dns.com"},
		},
		{
			url:  "tls://9.9.9.9:8853?verify=dns.quad9.net",
			ok:   true,
			want: bootstrapServer{kind: "tls", addr: netip.MustParseAddrPort("9.9.9.9:8853"), serverName: "dns.quad9.net"},
		},
		{
			url:  "doh://dns.example.net/custom?ip=2001:db8::1",
			ok:   true,
			want: bootstrapServer{kind: "https", addr: netip.MustParseAddrPort("[2001:db8::1]:443"), serverName: "dns.example.net", path: "/custom"},
		},
		{
			url:  "https://[2001:db8::53]?verify=dns.example.net",
			ok:   true,
			want: bootstrapServer{kind: "https", addr: netip.MustParseAddrPort("[2001:db8::53]:443"), serverName: "dns.example.net"},
		},
		{
			url:  "dns://192.0.2.53",
			ok:   true,
			want: bootstrapServer{kind: "udp", addr: netip.MustParseAddrPort("192.0.2.53:53")},
		},
		{
			url:  "tcp://192.0.2.53:5353",
			ok:   true,
			want: bootstrapServer{kind: "tcp", addr: netip.MustParseAddrPort("192.0.2.53:5353")},
		},
		// Without an IP address.
		{url: "dot://dns.example.net", ok: false},
		{url: "doh://dns.example.net/dns-query", ok: false},
		{url: "dns://dns.example.net", ok: false},
		// Without a name to verify the certificate.
		{url: "dot://192.0.2.1", ok: false},
		{url: "ftp://192.0.2.1", ok: false},
		{url: "dns://192.0.2.1:0", ok: false},
		{url: "dns://192.0.2.1:99999", ok: false},
		{url: "://", ok: false},
	}

	for _, tc := range tests {
		got, ok := parseBootstrapServer(tc.url)
		if ok != tc.ok {
			t.Errorf("%s: ok = %t, want %t", tc.url, ok, tc.ok)
			continue
		}
		if ok && got != tc.want {
			t.Errorf("%s: got %+v, want %+v", tc.url, got, tc.want)
		}
	}
}

func TestAnswerIPs(t *testing.T) {
	t.Parallel()

	tests := []struct {
		records []string
		want    []string
	}{
		{records: []string{"vpn.example. A 192.0.2.1"}, want: []string{"192.0.2.1"}},
		{records: []string{"vpn.example. AAAA 2001:db8::1"}, want: []string{"2001:db8::1"}},
		{records: []string{"vpn.example. CNAME a.example.", "a.example. A 192.0.2.1"}, want: []string{"192.0.2.1"}},
		// From blocking resolvers.
		{records: []string{"vpn.example. A 0.0.0.0"}},
		{records: []string{"vpn.example. AAAA ::"}},
		{records: []string{"vpn.example. A 0.0.0.0", "vpn.example. A 192.0.2.1"}, want: []string{"192.0.2.1"}},
	}

	for _, tc := range tests {
		reply := new(dns.Msg)
		for _, record := range tc.records {
			rr, err := dns.NewRR(record)
			if err != nil {
				t.Fatal(err)
			}
			reply.Answer = append(reply.Answer, rr)
		}
		var got []string
		for _, ip := range answerIPs(reply) {
			got = append(got, ip.String())
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%v: got %v, want %v", tc.records, got, tc.want)
		}
	}
}
