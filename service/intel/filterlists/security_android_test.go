//go:build android

package filterlists

import (
	"reflect"
	"testing"
)

func TestAppendSecuritySourcesSkipsMixedLists(t *testing.T) { //nolint:paralleltest // the package TestMain shares state.
	index := &ListIndexFile{
		Sources: []Source{
			{ID: "ads-and-malware", Category: "BAD", Name: "Ads and Malware Collection", Description: "Many ads and malware domains."},
			{ID: "nasty", Category: "BAD", Name: "Bad Domains", Description: "List of ad, malware, tracking, anti-adblock and other nasty services."},
			{ID: "phish", Category: "BAD", Name: "Phishing Army", Description: ""},
			{ID: "malware-only", Category: "BAD", Name: "Malware Domain List", Description: "Domains that serve malicious software."},
			{ID: "general", Category: "BAD", Name: "List of Bad Stuff", Description: "Miscellaneous bad stuff."},
			{ID: "antimalwareish", Category: "TRAC", Name: "Antimalwareish Trackers", Description: "Trackers only."},
		},
	}

	// The mixed lists stay out unless a category already names them, so an
	// unbreak match can lift what they block. Plain malware and phishing lists
	// are added, wherever they are filed.
	got := appendSecuritySources([]string{"mal-1"}, index)
	want := []string{"mal-1", "malware-only", "phish"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("security sources = %v, want %v", got, want)
	}
}
