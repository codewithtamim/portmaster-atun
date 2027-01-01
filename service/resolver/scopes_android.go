//go:build android

package resolver

import "slices"

func init() {
	// These also exist in the public DNS, and Android has no local resolvers
	// that could answer them.
	specialUseDomains = slices.DeleteFunc(specialUseDomains, func(domain string) bool {
		return domain == ".example.com." || domain == ".example.net." || domain == ".example.org."
	})
}
