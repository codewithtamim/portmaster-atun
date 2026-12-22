//go:build android

package updates

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/safing/portmaster/base/log"
)

// basicBundleTag is the prerelease tag of the reduced filter list index bundled
// with the app. It is unsigned, as its lists differ from the release.
const basicBundleTag = "basic"

// geoIPFiles are only downloaded when needed, as they make up most of the intel data.
var geoIPFiles = []string{"geoipv4.mmdb", "geoipv6.mmdb"}

// loadInstalledIndex also accepts the unsigned index of the bundled lists, as only
// the app itself can write to its private storage.
func (u *Updater) loadInstalledIndex(path string) (*Index, error) {
	index, err := LoadIndex(path, u.cfg.Platform, u.cfg.Verify)
	if err == nil || u.cfg.Name != intelUpdaterName || u.cfg.Verify == nil {
		return index, err
	}
	unsigned, unsignedErr := LoadIndex(path, u.cfg.Platform, nil)
	if unsignedErr != nil || !isBasicBundle(unsigned) {
		return index, err
	}
	return unsigned, nil
}

// isBasicBundle returns whether the index is from the basic bundle. A publish date
// in the future is refused, as it would block all upgrades.
func isBasicBundle(index *Index) bool {
	return index.versionNum != nil && index.versionNum.Prerelease() == basicBundleTag &&
		!index.Published.After(time.Now())
}

// verifyInstalled verifies the installed files, but allows unneeded GeoIP files to
// be missing.
func (u *Updater) verifyInstalled(index *Index) error {
	for _, artifact := range index.Artifacts {
		path := filepath.Join(u.cfg.Directory, artifact.Filename)
		if u.skipsArtifact(artifact) {
			if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
				continue
			}
		}
		if err := CheckSHA256SumFile(path, artifact.SHA256); err != nil {
			return fmt.Errorf("verify %s: %w", artifact.Filename, err)
		}
	}
	return nil
}

// skipsArtifact returns whether the artifact is a GeoIP file that is not needed.
func (u *Updater) skipsArtifact(artifact *Artifact) bool {
	return u.cfg.Name == intelUpdaterName && slices.Contains(geoIPFiles, artifact.Filename) && !u.geoIPWanted()
}

// geoIPMarker returns the path of the file that marks GeoIP as needed.
func (u *Updater) geoIPMarker() string {
	return filepath.Clean(u.cfg.Directory) + ".geoip"
}

func (u *Updater) geoIPWanted() bool {
	if _, err := os.Stat(u.geoIPMarker()); err == nil {
		return true
	}
	return u.geoIPInstalled(false)
}

// geoIPInstalled returns whether any, or with all set every, GeoIP file is installed.
func (u *Updater) geoIPInstalled(all bool) bool {
	for _, name := range geoIPFiles {
		_, err := os.Stat(filepath.Join(u.cfg.Directory, name))
		switch {
		case err == nil && !all:
			return true
		case err != nil && all:
			return false
		}
	}
	return all
}

func (u *Updater) geoIPMissing() bool {
	return u.cfg.Name == intelUpdaterName && u.geoIPWanted() && !u.geoIPInstalled(true)
}

func (u *Updater) noteGeoIPWanted() {
	if err := os.WriteFile(u.geoIPMarker(), nil, 0o600); err != nil {
		log.Warningf("updates/%s: failed to record that GeoIP is needed: %s", u.cfg.Name, err)
	}
}
