//go:build !android

package profile

func registerPlatformPolicyOptions() error {
	return nil
}

func preventBypassingDefault() bool { return true }

func removeOutOfScopeDNSDefault() bool { return true }

func applyPlatformPolicyOptions(lp *LayeredProfile) {
	lp.BlockOnMobile = func() bool { return false }
	lp.BlockOnLock = func() bool { return false }
	lp.BlockOnWifi = func() bool { return false }
}
