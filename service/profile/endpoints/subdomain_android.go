//go:build android

package endpoints

import "strings"

// deniedExactMatchesSubdomain returns whether the domain is a subdomain of a
// blocked exact domain. Allowed domains only match exactly.
func deniedExactMatchesSubdomain(ep *EndpointDomain, domain string) bool {
	if ep.Permitted {
		return false
	}
	return strings.HasSuffix(domain, "."+ep.Domain)
}
