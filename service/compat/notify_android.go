//go:build android

package compat

import (
	"sync"
	"time"

	"github.com/safing/portmaster/base/notifications"
	"github.com/safing/portmaster/base/utils/aconn"
	"github.com/safing/portmaster/base/utils/anotif"
	"github.com/safing/portmaster/service/mgr"
	"github.com/safing/portmaster/service/process"
)

const secureDNSQuietPeriod = 30 * time.Second

// androidFirstAppUID is the first UID that does not belong to the system.
const androidFirstAppUID = 10000

var secureDNSSkippedIssue = &appIssue{
	id:    "compat:secure-dns-skipped-%s",
	title: "%s uses its own secure DNS",
}

// ReportSecureDNSSkipped reports an app whose own secure DNS is not blocked.
func ReportSecureDNSSkipped(p *process.Process) {
	module.mgr.Go("report skipped secure dns", func(_ *mgr.WorkerCtx) error {
		secureDNSSkippedIssue.notify(p)
		return nil
	})
}

var (
	secureDNSClearMu sync.Mutex
	secureDNSClear   = map[string]*time.Timer{}
)

// shownByPlatform reports whether the issue was already shown. Secure DNS
// warnings are shown immediately, without the incident threshold.
func shownByPlatform(issue *appIssue, proc *process.Process, eventID string) bool {
	if !anotif.Handles() {
		return false
	}
	if deliverSecureDNSImmediately(issue, proc, eventID) {
		return true
	}
	return anotif.AlreadyDelivered(eventID)
}

func showNotification(n *notifications.Notification) {
	// Profile names are chosen by apps and may contain formatting characters.
	n.Title = aconn.StripUnsafeText(n.Title)
	n.Message = aconn.StripUnsafeText(n.Message)
	if anotif.Handles() {
		anotif.Deliver(n.EventID, n.Title, n.Message)
		return
	}
	notifications.Notify(n)
}

func deliverSecureDNSImmediately(issue *appIssue, proc *process.Process, eventID string) bool {
	if proc == nil {
		return false
	}
	// The UI already warns about Android's Private DNS.
	system := proc.UserID < androidFirstAppUID
	if system && issue == secureDNSSkippedIssue {
		return true
	}
	name := notifyAppName(proc)
	switch issue {
	case secureDNSSkippedIssue:
		anotif.Deliver(
			eventID,
			"App "+name+" uses its own secure DNS",
			"Lookups from the app "+name+" skip Portmaster. Turn off secure DNS in that app.",
		)
	case secureDNSBypassIssue:
		if system {
			anotif.Deliver(
				eventID,
				"Portmaster blocked Android's Private DNS",
				"No app can look up names while Android's Private DNS is on and Portmaster blocks secure DNS. Turn Private DNS off in Android's network settings.",
			)
			break
		}
		anotif.Deliver(
			eventID,
			"Portmaster blocked the secure DNS of app "+name,
			"Its lookups stay filtered. If the app "+name+" doesn't connect, turn off secure DNS in that app.",
		)
	default:
		return false
	}
	armSecureDNSClear(eventID)
	return true
}

// notifyAppName returns the quoted app label and the package name. The label is
// chosen by the app and must not pass for text by Portmaster.
func notifyAppName(proc *process.Process) string {
	label := aconn.SafeLabel(proc.Name)
	pkg := aconn.SafeLabel(proc.ExecName)
	switch {
	case label == "" && pkg == "":
		return "(unknown)"
	case label == "":
		return pkg
	case pkg == "" || pkg == label:
		return "\u201c" + label + "\u201d"
	default:
		return "\u201c" + label + "\u201d (" + pkg + ")"
	}
}

func armSecureDNSClear(eventID string) {
	secureDNSClearMu.Lock()
	defer secureDNSClearMu.Unlock()
	if timer := secureDNSClear[eventID]; timer != nil {
		timer.Stop()
	}
	var timer *time.Timer
	timer = time.AfterFunc(secureDNSQuietPeriod, func() {
		secureDNSClearMu.Lock()
		defer secureDNSClearMu.Unlock()
		// Check if a newer timer took over after this one fired.
		if secureDNSClear[eventID] != timer {
			return
		}
		delete(secureDNSClear, eventID)
		anotif.Retract(eventID)
	})
	secureDNSClear[eventID] = timer
}
