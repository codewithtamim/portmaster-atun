//go:build android

package service

import (
	"path/filepath"

	"github.com/safing/portmaster/service/configure"
	"github.com/safing/portmaster/service/updates"
)

func makePlatformUpdateConfigs(svcCfg *ServiceConfig) (binaryUpdateConfig, intelUpdateConfig *updates.Config, err error) {
	binaryUpdateConfig = &updates.Config{
		Name:              configure.DefaultBinaryIndexName,
		Directory:         svcCfg.BinDir,
		DownloadDirectory: filepath.Join(svcCfg.DataDir, "download_binaries"),
		PurgeDirectory:    filepath.Join(svcCfg.DataDir, "upgrade_obsolete_binaries"),
		Ignore:            []string{},
		IndexURLs:         svcCfg.BinariesIndexURLs,
		IndexFile:         "index.json",
		Verify:            svcCfg.VerifyBinaryUpdates,
		AutoCheck:         false,
		AutoDownload:      false,
		AutoApply:         false,
		NeedsRestart:      false,
		Notify:            false,
		// The core is updated with the APK, but BinaryUpdates must not be nil.
		Disabled: true,
	}
	intelUpdateConfig = &updates.Config{
		Name:              configure.DefaultIntelIndexName,
		Directory:         filepath.Join(svcCfg.DataDir, "intel"),
		DownloadDirectory: filepath.Join(svcCfg.DataDir, "download_intel"),
		PurgeDirectory:    filepath.Join(svcCfg.DataDir, "upgrade_obsolete_intel"),
		IndexURLs:         svcCfg.IntelIndexURLs,
		IndexFile:         "index.json",
		Verify:            svcCfg.VerifyIntelUpdates,
		AutoCheck:         true,
		AutoDownload:      true,
		AutoApply:         true,
		NeedsRestart:      false,
		Notify:            false,
	}

	return binaryUpdateConfig, intelUpdateConfig, nil
}
