//go:build !android

package status

func (s *Status) registerPlatformAPI() error {
	return nil
}
