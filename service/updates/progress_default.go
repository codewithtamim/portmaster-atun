//go:build !android

package updates

import "context"

type progressTracker struct{}

func (u *Updater) beginProgress() {}

func (u *Updater) endProgress(error) {}

func (d *Downloader) countExistingFile(string, string) {}

func (d *Downloader) checkStorage(context.Context) error { return nil }
