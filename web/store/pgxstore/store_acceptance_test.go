//go:build acceptance

package pgxstore_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/screwyprof/delegator/migrator/migratortest"
	"github.com/screwyprof/delegator/web/store/pgxstore"
	"github.com/screwyprof/delegator/web/tezos"
)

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
