//go:build android

package netquery

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReusedConnectionIDKeepsTheOlderHistoryRow(t *testing.T) { //nolint:paralleltest // uses the package-level module.
	db := newTestDatabase(t)
	ctx := context.Background()

	const processKey = "test-process"
	id := makeNqIDFromParts(processKey, "17-10.0.0.2-35781-10.0.0.3-53")
	first := time.Now().Add(-2 * time.Hour).Truncate(time.Second)
	firstEnded := first.Add(time.Second)
	second := time.Now().Add(-time.Hour).Truncate(time.Second)

	require.NoError(t, db.Save(ctx, Conn{ID: id, ProfileID: "local/app", Started: first, Ended: &firstEnded}, true))
	require.NoError(t, db.Save(ctx, Conn{ID: id, ProfileID: "local/app", Started: second}, true))
	assert.Equal(t, 2, countRows(t, db, "SELECT COUNT(*) AS count FROM history.connections"), "the older connection keeps its own row")

	// An update of the same connection changes its row and adds none.
	secondEnded := second.Add(time.Second)
	require.NoError(t, db.Save(ctx, Conn{ID: id, ProfileID: "local/app", Started: second, Ended: &secondEnded}, true))
	assert.Equal(t, 2, countRows(t, db, "SELECT COUNT(*) AS count FROM history.connections"))
}
