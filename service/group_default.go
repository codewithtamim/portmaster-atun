//go:build !android

package service

import "github.com/safing/portmaster/service/mgr"

func interceptionModuleForServiceGroup(m *mgr.GroupModule) mgr.Module {
	return m
}
