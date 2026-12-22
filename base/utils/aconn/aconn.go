// Package aconn attributes connections to Android apps and holds the device state.
package aconn

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// UnknownUID is the owner reported when no UID could be attributed.
const UnknownUID = -1

// OwnerResolver looks up connection owners with ConnectivityManager.getConnectionOwnerUid,
// which only knows connections that are routed through the VPN of the calling app.
type OwnerResolver interface {
	// GetConnectionOwnerUid returns -1 if the owner is unknown.
	GetConnectionOwnerUid(protocol int32, localAddr string, localPort int32, remoteAddr string, remotePort int32) int32
}

// AppInfoProvider returns the app details of a UID as a JSON encoded AppInfo.
type AppInfoProvider interface {
	GetAppInfoJSON(uid int32) string
}

// AppInfo describes the app that owns a UID.
type AppInfo struct {
	UID          int      `json:"uid"`
	PackageName  string   `json:"packageName"`
	Packages     []string `json:"packages"` // All packages sharing this UID.
	Label        string   `json:"label"`
	SharedUserID string   `json:"sharedUserId,omitempty"` // Set when multiple user apps share the UID.
	SystemApp    bool     `json:"systemApp"`
	VersionName  string   `json:"versionName"`

	// SourceDir changes with every app update and must not be used to identify an app.
	SourceDir string `json:"sourceDir"`

	// AndroidUser is uid / 100000. It separates cloned apps from the original.
	AndroidUser int `json:"androidUser,omitempty"`

	// Signer is the hex SHA-256 of the current signing certificate, or of all if there are multiple.
	Signer string `json:"signer,omitempty"`

	// SignerHistory holds the SHA-256 of all current and rotated signing certificates.
	SignerHistory []string `json:"signerHistory,omitempty"`
}

// SignedBySameDeveloper returns whether known is a current or previous signer of the app.
func (a *AppInfo) SignedBySameDeveloper(known string) bool {
	if a == nil || known == "" {
		return false
	}
	return strings.EqualFold(a.Signer, known) ||
		slices.ContainsFunc(a.SignerHistory, func(signer string) bool {
			return strings.EqualFold(signer, known)
		})
}

// Name returns the user visible app name, falling back to the package name.
func (a *AppInfo) Name() string {
	if a == nil {
		return ""
	}
	if label := SafeLabel(a.Label); label != "" {
		return label
	}
	return a.PackageName
}

// MaxLabelLength is the maximum length of an app label in characters.
const MaxLabelLength = 50

// SafeLabel returns the first line of an app label, cleaned and shortened to
// MaxLabelLength. Labels are controlled by the app and could spoof Portmaster messages.
func SafeLabel(label string) string {
	if i := strings.IndexAny(label, "\r\n\u0085\u2028\u2029"); i >= 0 {
		label = label[:i]
	}
	label = StripUnsafeText(label)
	if runes := []rune(label); len(runes) > MaxLabelLength {
		return strings.TrimSpace(string(runes[:MaxLabelLength-1])) + "\u2026"
	}
	return label
}

// StripUnsafeText removes control, format and bidi characters and collapses
// all whitespace to single spaces.
func StripUnsafeText(text string) string {
	var b strings.Builder
	space := false
	for _, r := range text {
		switch {
		case r == utf8.RuneError:
			continue
		case unicode.IsSpace(r) || unicode.In(r, unicode.Zl, unicode.Zp):
			space = b.Len() > 0
			continue
		case unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Co, unicode.Cs) || !unicode.IsPrint(r):
			continue
		}
		if space {
			b.WriteByte(' ')
			space = false
		}
		b.WriteRune(r)
	}
	return b.String()
}
