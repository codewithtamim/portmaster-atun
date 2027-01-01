//go:build !android

package endpoints

func deniedExactMatchesSubdomain(_ *EndpointDomain, _ string) bool {
	return false
}
