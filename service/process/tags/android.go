//go:build android

package tags

import (
	"strconv"

	"github.com/safing/portmaster/base/log"
	"github.com/safing/portmaster/base/utils/aconn"
	"github.com/safing/portmaster/service/process"
	"github.com/safing/portmaster/service/profile"
)

func init() {
	err := process.RegisterTagHandler(new(AndroidHandler))
	if err != nil {
		panic(err)
	}
}

const (
	androidName = "Android"
)

// AndroidHandler handles Android apps.
type AndroidHandler struct{}

// Name returns the tag handler name.
func (h *AndroidHandler) Name() string {
	return androidName
}

// TagDescriptions returns a list of all possible tags and their description
// of this handler.
func (h *AndroidHandler) TagDescriptions() []process.TagDescription {
	return []process.TagDescription{
		{
			ID:          profile.AndroidPackageTagKey,
			Name:        "Android Package",
			Description: "The package name of the Android app that owns the connection.",
		},
		{
			ID:          profile.AndroidUserPackageTagKey,
			Name:        "Android Package of Another User",
			Description: "The package and Android user of a cloned app, kept apart from the original.",
		},
		{
			ID:          profile.AndroidUIDTagKey,
			Name:        "Android UID",
			Description: "The UID that the Android app runs as. Apps may be reassigned a UID after reinstalling.",
		},
		{
			ID:          profile.AndroidSharedUserTagKey,
			Name:        "Android Shared User",
			Description: "The sharedUserId of apps that are one firewall identity.",
		},
		{
			ID:          profile.AndroidSignerTagKey,
			Name:        "Android Signer",
			Description: "The SHA-256 of the app's signing certificate. Not used to match apps.",
		},
	}
}

// AddTags adds tags to the given process.
func (h *AndroidHandler) AddTags(p *process.Process) {
	// Special processes have a negative UID.
	if p.UserID < 0 {
		return
	}

	info, err := aconn.GetAppInfo(p.UserID)
	if err != nil {
		// Services of Android may not have an app package.
		if !process.IsAndroidSystemUID(p.UserID) {
			log.Warningf("tags: failed to get android app info for uid %d: %s", p.UserID, err)
		}
		return
	}

	if info.Signer != "" {
		p.Tags = append(p.Tags, profile.Tag{Key: profile.AndroidSignerTagKey, Value: info.Signer})
	}

	if info.SharedUserID != "" {
		p.Tags = append(p.Tags, profile.Tag{
			Key:   profile.AndroidSharedUserTagKey,
			Value: profile.AndroidUserIdentity(info.SharedUserID, info.AndroidUser),
		})
		return
	}

	packageKey := profile.AndroidPackageTagKey
	if info.AndroidUser > 0 {
		packageKey = profile.AndroidUserPackageTagKey
	}
	p.Tags = append(p.Tags,
		profile.Tag{
			Key:   packageKey,
			Value: profile.AndroidUserIdentity(info.PackageName, info.AndroidUser),
		},
		profile.Tag{
			Key:   profile.AndroidUIDTagKey,
			Value: strconv.Itoa(info.UID),
		},
	)
}

// CreateProfile creates a profile based on the tags of the process.
// Returns nil to skip.
func (h *AndroidHandler) CreateProfile(p *process.Process) *profile.Profile {
	tag, ok := p.GetTag(profile.AndroidSharedUserTagKey)
	if !ok {
		tag, ok = p.GetTag(profile.AndroidPackageTagKey)
	}
	if !ok {
		tag, ok = p.GetTag(profile.AndroidUserPackageTagKey)
	}
	if !ok {
		return nil
	}

	// Open connections keep the process of the previous identity, whose profile is
	// gone. An empty one would drop the settings.
	info, err := aconn.GetAppInfo(p.UserID)
	if err == nil && !tagIsCurrent(tag, info) {
		current, err := profile.FindAndroidAppProfile(info)
		if err != nil {
			log.Warningf("tags: failed to find the profile of %s: %s", info.PackageName, err)
		} else if current != nil {
			return current
		}
	}

	return profile.New(&profile.Profile{
		Source: profile.SourceLocal,
		Name:   p.Name,
		Fingerprints: []profile.Fingerprint{
			{
				Type:      profile.FingerprintTypeTagID,
				Key:       tag.Key,
				Operation: profile.FingerprintOperationEqualsID,
				Value:     tag.Value,
			},
		},
		UsePresentationPath: false,
	})
}

func tagIsCurrent(tag profile.Tag, info *aconn.AppInfo) bool {
	identity := info.PackageName
	if info.SharedUserID != "" {
		identity = info.SharedUserID
	}
	return (tag.Key == profile.AndroidSharedUserTagKey) == (info.SharedUserID != "") &&
		tag.Value == profile.AndroidUserIdentity(identity, info.AndroidUser)
}
