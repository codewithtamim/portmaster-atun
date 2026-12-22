//go:build android

package profile

import (
	"strconv"
	"strings"
)

// AndroidPackageTagKey is the tag key for the package name of an app.
const AndroidPackageTagKey = "android-package"

// AndroidSharedUserTagKey is the tag key for the sharedUserId of a group of apps.
const AndroidSharedUserTagKey = "android-shared-user"

// AndroidUserPackageTagKey is the tag key for a package of another Android user,
// such as a cloned app. The value has the form "<package>@<user>".
const AndroidUserPackageTagKey = "android-user-package"

// AndroidUIDTagKey is the tag key for the UID of an app.
// Do not use it as a fingerprint, as Android reuses UIDs.
const AndroidUIDTagKey = "android-uid"

// AndroidSignerTagKey is the tag key for the SHA-256 of the signing certificate.
// Do not use it as a fingerprint, as all apps of a developer share it.
const AndroidSignerTagKey = "android-signer"

// SplitAndroidUserIdentity splits "<identity>@<user>" into its parts.
// The user is 0 if there is no user suffix.
func SplitAndroidUserIdentity(value string) (string, int) {
	at := strings.LastIndexByte(value, '@')
	if at <= 0 {
		return value, 0
	}
	user, err := strconv.Atoi(value[at+1:])
	if err != nil || user <= 0 {
		return value, 0
	}
	return value[:at], user
}

// AndroidUserIdentity returns "<identity>@<user>", or just the identity for user 0.
func AndroidUserIdentity(value string, user int) string {
	if user <= 0 {
		return value
	}
	return value + "@" + strconv.Itoa(user)
}
