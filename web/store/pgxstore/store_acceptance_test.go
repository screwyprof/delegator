//go:build acceptance

package pgxstore_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/screwyprof/delegator/migrator/migratortest"
	scraperstore "github.com/screwyprof/delegator/scraper/store/pgxstore"
	"github.com/screwyprof/delegator/web/store/pgxstore"
	"github.com/screwyprof/delegator/web/tezos"
)

// Restarting a Postgres that keeps its data in memory loses the tables. The database then answers, but
// every request fails, so that must not count as healthy.
func TestPing(t *testing.T) {
	t.Parallel()

	// Arrange
	db := migratortest.CreateScraperTestDatabase(t, "../../../migrator/migrations", 0)
	t.Cleanup(db.Close)

	finder := pgxstore.New(db)

	// Assert: no delegations yet is fine, the scraper may still be loading them
	require.NoError(t, finder.Ping(t.Context()))

	// Act
	_, err := db.Exec(t.Context(), "DROP TABLE delegations")
	require.NoError(t, err)

	// Assert
	require.ErrorIs(t, finder.Ping(t.Context()), pgxstore.ErrNotReady)
}

// The scraper's store records the first complete load, and the web store reads it.
func TestCaughtUp(t *testing.T) {
	t.Parallel()

	// Arrange
	db := migratortest.CreateScraperTestDatabase(t, "../../../migrator/migrations", 42)
	t.Cleanup(db.Close)

	finder := pgxstore.New(db)

	// Assert: a checkpoint alone only says where the load starts
	caughtUp, err := finder.CaughtUp(t.Context())
	require.NoError(t, err)
	require.False(t, caughtUp)

	// Act
	require.NoError(t, scraperstore.New(db).MarkCaughtUp(t.Context()))

	// Assert
	caughtUp, err = finder.CaughtUp(t.Context())
	require.NoError(t, err)
	require.True(t, caughtUp)

	// Act: the database is replaced by a new one, whose tables the migrator hasn't created yet
	_, err = db.Exec(t.Context(), "DROP TABLE scraper_checkpoint")
	require.NoError(t, err)

	// Assert
	caughtUp, err = finder.CaughtUp(t.Context())
	require.NoError(t, err)
	require.False(t, caughtUp)
}

// The log is the only place a failed query's cause shows up, so the error must carry it even when
// the statement is already cached on the connection.
func TestFindDelegationsReportsTheCause(t *testing.T) {
	t.Parallel()

	// Arrange
	db := migratortest.CreateScraperTestDatabase(t, "../../../migrator/migrations", 0)
	t.Cleanup(db.Close)

	finder := pgxstore.New(db)
	criteria, err := tezos.NewDelegationsCriteria(0, 0, 0)
	require.NoError(t, err)

	lock, err := db.Begin(t.Context())
	require.NoError(t, err)
	t.Cleanup(func() { _ = lock.Rollback(context.WithoutCancel(t.Context())) })

	// Runs on another connection than the lock's, and caches the statement there.
	_, err = finder.FindDelegations(t.Context(), criteria)
	require.NoError(t, err)

	_, err = lock.Exec(t.Context(), "LOCK TABLE delegations IN ACCESS EXCLUSIVE MODE")
	require.NoError(t, err)

	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()

	// Act
	_, err = finder.FindDelegations(ctx, criteria)

	// Assert
	require.ErrorIs(t, err, pgxstore.ErrQueryFailed)
	require.ErrorIs(t, err, context.DeadlineExceeded)
}
