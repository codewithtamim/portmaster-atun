//go:build !android

package service

import "github.com/safing/portmaster/service/updates"

func makePlatformUpdateConfigs(_ *ServiceConfig) (binaryUpdateConfig, intelUpdateConfig *updates.Config, err error) {
	return nil, nil, nil
}
