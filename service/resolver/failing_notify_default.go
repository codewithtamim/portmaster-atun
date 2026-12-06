//go:build !android

package resolver

func platformNotifyFailingResolvers() {}

func platformResetFailingResolvers() {}

func platformNoteQueryError(error) {}
