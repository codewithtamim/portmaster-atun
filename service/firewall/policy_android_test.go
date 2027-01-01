//go:build android

package firewall

import (
	"testing"

	"github.com/safing/portmaster/service/process"
)

func TestExemptWhileLocked(t *testing.T) {
	tests := []struct {
		name string
		uid  int
		want bool
	}{
		{"undefined", process.UndefinedProcessID, false},
		{"unidentified", process.UnidentifiedProcessID, false},
		{"unsolicited", process.UnsolicitedProcessID, false},
		{"root", 0, true},
		{"system", 1000, true},
		{"shell", 2000, true},
		{"last system uid", androidFirstAppUID - 1, true},
		{"first app uid", androidFirstAppUID, false},
		{"app", 10168, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			proc := &process.Process{UserID: tt.uid, ExecName: "com.example.app"}
			if got := exemptWhileLocked(proc); got != tt.want {
				t.Errorf("exemptWhileLocked(uid %d) = %v, want %v", tt.uid, got, tt.want)
			}
		})
	}
}
