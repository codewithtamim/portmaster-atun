//go:build android

package binmeta

import "context"

// GetIconAndName returns nothing on Android, as the app itself gets icons and
// names from the PackageManager.
func GetIconAndName(_ context.Context, _ string, _ string) (icon *Icon, name string, err error) {
	return nil, "", nil
}
