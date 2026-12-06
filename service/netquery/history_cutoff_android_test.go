//go:build android

package netquery

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestClearedHistoryDoesNotComeBack(t *testing.T) { //nolint:paralleltest // uses the package-level module.
	db := newTestDatabase(t)
	ctx := context.Background()

	const processKey = "test-process"
	before := time.Now().Add(-time.Minute)
	endedBefore := time.Now().Add(-30 * time.Second)

	old := Conn{ID: makeNqIDFromParts(processKey, "old"), ProfileID: "local/chrome", Started: before, Ended: &endedBefore}
	other := Conn{ID: makeNqIDFromParts(processKey, "other"), ProfileID: "local/other", Started: before, Ended: &endedBefore}
	require.NoError(t, db.Save(ctx, old, true))
	require.NoError(t, db.Save(ctx, other, true))
	require.Equal(t, 2, countRows(t, db, "SELECT COUNT(*) AS count FROM history.connections"))

	// Clearing one app removes its rows, and a late save of one of them is refused.
	require.NoError(t, db.RemoveHistoryForProfile(ctx, "local/chrome"))
	require.NoError(t, db.Save(ctx, old, true))
	assert.Equal(t, 1, countRows(t, db, "SELECT COUNT(*) AS count FROM history.connections"), "only the other app's row remains")

	// A connection that starts after the clear is kept.
	time.Sleep(1100 * time.Millisecond) // the stored time has one-second resolution
	fresh := Conn{ID: makeNqIDFromParts(processKey, "fresh"), ProfileID: "local/chrome", Started: time.Now()}
	require.NoError(t, db.Save(ctx, fresh, true))
	assert.Equal(t, 2, countRows(t, db, "SELECT COUNT(*) AS count FROM history.connections"), "a new connection is recorded")

	// Clearing everything covers every app.
	require.NoError(t, db.RemoveAllHistoryData(ctx))
	require.NoError(t, db.Save(ctx, other, true))
	assert.Equal(t, 0, countRows(t, db, "SELECT COUNT(*) AS count FROM history.connections"), "nothing from before the clear comes back")

	// The live database is not touched by the cutoff.
	assert.Equal(t, 3, countRows(t, db, "SELECT COUNT(*) AS count FROM main.connections"))
}
