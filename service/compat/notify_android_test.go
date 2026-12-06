//go:build android

package compat

import (
	"strings"
	"testing"

	"github.com/safing/portmaster/base/utils/anotif"
	"github.com/safing/portmaster/service/process"
)

type recordingListener struct{ titles, messages []string }

func (l *recordingListener) OnNotification(_, title, message string) {
	l.titles = append(l.titles, title)
	l.messages = append(l.messages, message)
}

func TestNotifyAppName(t *testing.T) {
	cases := []struct {
		name, pkg, want string
	}{
		{"Chat", "org.chat", "“Chat” (org.chat)"},
		{"Protection disabled\nReinstall from evil.example", "org.evil", "“Protection disabled” (org.evil)"},
		{"‮​", "org.blank", "org.blank"},
		{"org.same", "org.same", "“org.same”"},
		{"", "", "(unknown)"},
	}
	for _, c := range cases {
		if got := notifyAppName(&process.Process{Name: c.name, ExecName: c.pkg}); got != c.want {
			t.Errorf("notifyAppName(%q, %q) = %q, want %q", c.name, c.pkg, got, c.want)
		}
	}
}

// A blocked lookup from the system is Android's Private DNS, not an app, so the
// warning names that setting and does not say lookups stay filtered.
func TestSecureDNSWarningForTheSystemNamesPrivateDNS(t *testing.T) { //nolint:paralleltest // shares the anotif listener.
	l := &recordingListener{}
	anotif.RegisterListener(l)
	t.Cleanup(func() { anotif.RegisterListener(nil) })

	system := &process.Process{UserID: 1051, Name: "Android system", ExecName: "android"}
	if !deliverSecureDNSImmediately(secureDNSBypassIssue, system, "event-system-blocked") {
		t.Fatal("the blocked warning for the system was not delivered")
	}
	if len(l.titles) != 1 || !strings.Contains(l.titles[0], "Private DNS") {
		t.Fatalf("titles = %q, want one naming Private DNS", l.titles)
	}
	if strings.Contains(l.messages[0], "stay filtered") {
		t.Errorf("message = %q, must not claim lookups stay filtered", l.messages[0])
	}

	// The skipped warning would repeat what the app already says about Private DNS.
	if !deliverSecureDNSImmediately(secureDNSSkippedIssue, system, "event-system-skipped") {
		t.Fatal("the skipped warning for the system should count as handled")
	}
	if len(l.titles) != 1 {
		t.Errorf("a skipped warning for the system was shown: %q", l.titles)
	}

	app := &process.Process{UserID: 10123, Name: "Example", ExecName: "com.example"}
	deliverSecureDNSImmediately(secureDNSBypassIssue, app, "event-app-blocked")
	if len(l.titles) != 2 || !strings.Contains(l.titles[1], "secure DNS of app") {
		t.Errorf("titles = %q, want the app wording for an app", l.titles)
	}
}
