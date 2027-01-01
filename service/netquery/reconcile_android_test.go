//go:build android

package netquery

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestConnectionLiveParsesRowIDs(t *testing.T) { //nolint:paralleltest // package state.
	for _, id := range []string{"uid-10312-6-1.2.3.4-1-5.6.7.8-443", "uid-", "6-1.2.3.4-1-5.6.7.8-443", ""} {
		require.False(t, connectionLive(id), id)
	}
}

func TestConnIDFromRow(t *testing.T) {
	t.Parallel()

	for _, connID := range []string{"6-10.0.0.2-1-5.6.7.8-443", "17-fd00::1-1-2606:4700::1-443", "1-10.0.0.2-5.6.7.8"} {
		for _, processKey := range []string{"uid-10312", "-2-0", "-3-0", "0-0"} {
			require.Equal(t, connID, connIDFromRow(makeNqIDFromParts(processKey, connID)))
		}
	}
}
