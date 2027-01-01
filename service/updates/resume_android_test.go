//go:build android

package updates

import "testing"

func TestContentRangeStartsAt(t *testing.T) {
	if !contentRangeStartsAt("bytes 1000-1999/2000", 1000) {
		t.Fatal("matching range refused")
	}
	if contentRangeStartsAt("bytes 0-1999/2000", 1000) {
		t.Fatal("range from the start accepted as a resume")
	}
	if contentRangeStartsAt("", 1000) {
		t.Fatal("missing header accepted")
	}
}
