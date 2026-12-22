//go:build !android

package updates

type progressTracker struct{}

func (u *Updater) beginProgress() {}

func (u *Updater) endProgress(error) {}

func (d *Downloader) countExistingFile(string, string) {}
