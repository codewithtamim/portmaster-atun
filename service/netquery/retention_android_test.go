//go:build android

package netquery

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/safing/portmaster/service/netquery/orm"
)

func TestCappedRetentionDaysCapsAtThirty(t *testing.T) {
	t.Parallel()

	cases := map[int64]int64{
		-1:  30,
		0:   30,
		1:   1,
		7:   7,
		30:  30,
		31:  30,
		365: 30,
	}
	for in, want := range cases {
		if got := cappedRetentionDays(in); got != want {
			t.Errorf("cappedRetentionDays(%d) = %d, want %d", in, got, want)
		}
	}
}

func TestHistoryPurgeAlsoRemovesOldRowsThatNeverEnded(t *testing.T) { //nolint:paralleltest // uses the package-level module.
	db := newTestDatabase(t)
	ctx := context.Background()

	const processKey = "test-process"
	longAgo := time.Now().Add(-40 * 24 * time.Hour)
	longAgoEnded := longAgo.Add(time.Minute)
	recent := time.Now().Add(-time.Hour)

	rows := []Conn{
		{ID: makeNqIDFromParts(processKey, "old-ended"), ProfileID: "local/app", Started: longAgo, Ended: &longAgoEnded},
		{ID: makeNqIDFromParts(processKey, "old-never-ended"), ProfileID: "local/app", Started: longAgo},
		{ID: makeNqIDFromParts(processKey, "recent-open"), ProfileID: "local/app", Started: recent},
	}
	for _, row := range rows {
		require.NoError(t, db.Save(ctx, row, true))
	}
	require.Equal(t, 3, countRows(t, db, "SELECT COUNT(*) AS count FROM history.connections"))

	// Rows whose end was never recorded, as an engine that lost the update leaves them.
	require.NoError(t, db.ExecuteWrite(ctx,
		"UPDATE history.connections SET active = TRUE, ended = NULL WHERE id LIKE '%never-ended' OR id LIKE '%recent-open'"))
	require.Equal(t, 2, countRows(t, db, "SELECT COUNT(*) AS count FROM history.connections WHERE active = TRUE"))

	threshold := time.Now().Add(-30 * 24 * time.Hour)
	require.NoError(t, db.ExecuteWrite(ctx, historyPurgeQuery, orm.WithNamedArgs(map[string]any{
		":profile":   "local/app",
		":threshold": threshold.Format(orm.SqliteTimeFormat),
	})))

	assert.Equal(t, 1, countRows(t, db, "SELECT COUNT(*) AS count FROM history.connections"), "only the recent row remains")
	assert.Equal(t, 1, countRows(t, db, "SELECT COUNT(*) AS count FROM history.connections WHERE active = TRUE"), "the recent open row is kept")
}
