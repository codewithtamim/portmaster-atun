//go:build android

package service

import "github.com/safing/portmaster/service/mgr"

// interceptionModuleForServiceGroup returns a placeholder, as interception can
// only be started once VpnService hands over a TUN fd via StartTun.
func interceptionModuleForServiceGroup(_ *mgr.GroupModule) mgr.Module {
	return &deferredModule{}
}

// deferredModule is skipped by mgr.Group because of its nil manager. A nil module
// would panic there.
type deferredModule struct{}

func (*deferredModule) Manager() *mgr.Manager { return nil }
func (*deferredModule) Start() error          { return nil }
func (*deferredModule) Stop() error           { return nil }
