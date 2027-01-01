//go:build android

package nameserver

import (
	"context"

	"github.com/miekg/dns"

	"github.com/safing/portmaster/base/utils/anet"
	"github.com/safing/portmaster/service/firewall"
	"github.com/safing/portmaster/service/netenv"
	"github.com/safing/portmaster/service/network"
	"github.com/safing/portmaster/service/network/netutils"
	"github.com/safing/portmaster/service/resolver"
	"github.com/safing/portmaster/service/routing"
	"github.com/safing/portmaster/service/wireguard"
)

// synthesizeAAAA answers AAAA queries for IPv4-only names with NAT64 addresses.
// The answer must not be cached, as the prefix belongs to the current network.
func synthesizeAAAA(ctx context.Context, conn *network.Connection, q *resolver.Query, rrCache *resolver.RRCache) *resolver.RRCache {
	if conn.Verdict == network.VerdictBlock || conn.Verdict == network.VerdictDrop {
		return rrCache
	}
	if rrCache == nil || q.QType != dns.Type(dns.TypeAAAA) || rrCache.RCode != dns.RcodeSuccess {
		return rrCache
	}
	if !leavesDirectly(conn) {
		return rrCache
	}
	if _, ok := anet.Nat64Prefix(); !ok {
		return rrCache
	}
	if rrCache.Resolver != nil && rrCache.Resolver.Type == resolver.ServerTypeEnv {
		return rrCache
	}
	for _, rr := range rrCache.Answer {
		if _, ok := rr.(*dns.AAAA); ok {
			return rrCache
		}
	}

	aQuery := *q
	aQuery.QType = dns.Type(dns.TypeA)
	aCache, err := resolver.Resolve(ctx, &aQuery)
	if err != nil || aCache == nil || aCache.RCode != dns.RcodeSuccess {
		return rrCache
	}
	aCache = firewall.FilterResolvedDNS(ctx, conn, &aQuery, aCache)
	if aCache == nil || conn.Verdict == network.VerdictBlock || conn.Verdict == network.VerdictDrop {
		return rrCache
	}

	answer, ok := nat64Answer(aCache.Answer)
	if !ok {
		return rrCache
	}
	out := rrCache.ShallowCopy()
	out.Answer = answer
	out.Ns = nil
	out.Expires = aCache.Expires
	out.Filtered = aCache.Filtered
	out.FilteredEntries = aCache.FilteredEntries
	return out
}

// leavesDirectly returns whether connections of the app are not tunneled. This must
// match the routing decision of the firewall.
func leavesDirectly(conn *network.Connection) bool {
	if layered := conn.Process().Profile(); layered != nil && !layered.UseSPN() {
		return true
	}
	switch routing.Current() {
	case routing.TargetWireGuard:
		return !wireguard.WantsTunnel() ||
			(wireguard.Status().State != wireguard.StateConnected && !routing.Lockdown())
	case routing.TargetSPN:
		return !netenv.ConnectedToSPN.IsSet() && !routing.Lockdown()
	default:
		return true
	}
}

// nat64Answer returns false if the answer has no global IPv4 addresses.
func nat64Answer(answer []dns.RR) ([]dns.RR, bool) {
	var out []dns.RR
	found := false
	for _, rr := range answer {
		switch v := rr.(type) {
		case *dns.CNAME:
			out = append(out, dns.Copy(v))
		case *dns.A:
			if !netutils.GetIPScope(v.A).IsGlobal() {
				continue
			}
			ip, ok := anet.SynthesizeNat64(v.A)
			if !ok {
				continue
			}
			out = append(out, &dns.AAAA{
				Hdr: dns.RR_Header{
					Name:   v.Hdr.Name,
					Rrtype: dns.TypeAAAA,
					Class:  v.Hdr.Class,
					Ttl:    v.Hdr.Ttl,
				},
				AAAA: ip,
			})
			found = true
		}
	}
	return out, found
}
