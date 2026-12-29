// Package pgxstore is the web API's PostgreSQL store: it finds pages of delegations by year
// and cursor.
package pgxstore

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/screwyprof/delegator/web/store/dbrow"
	"github.com/screwyprof/delegator/web/tezos"
)

// Sentinel errors for store operations.
var (
	ErrQueryFailed = errors.New("delegation query failed")
	ErrNotReady    = errors.New("delegations table can't be read")
)

// undefinedTable is the SQLSTATE for a query on a table that doesn't exist.
const undefinedTable = "42P01"

// DelegationsFinder implements delegation querying using pgx.
type DelegationsFinder struct {
	pool *pgxpool.Pool
}

// New creates a PostgreSQL delegations finder over pool. The caller owns pool and closes it.
func New(pool *pgxpool.Pool) *DelegationsFinder {
	return &DelegationsFinder{pool: pool}
}

// Ping reports whether delegations can be read, which takes more than a database that answers: the table
// is missing until the migrator has run. An empty table is fine.
func (f *DelegationsFinder) Ping(ctx context.Context) error {
	if _, err := f.pool.Exec(ctx, "SELECT FROM delegations LIMIT 1"); err != nil {
		return fmt.Errorf("%w: %w", ErrNotReady, err)
	}

	return nil
}

// CaughtUp reports whether the scraper has loaded the whole history into this database once. A
// database without tables is a new one, so that is a no rather than an error.
func (f *DelegationsFinder) CaughtUp(ctx context.Context) (bool, error) {
	var caughtUp bool

	err := f.pool.QueryRow(ctx, "SELECT EXISTS (SELECT FROM scraper_checkpoint WHERE caught_up_at IS NOT NULL)").
		Scan(&caughtUp)

	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == undefinedTable {
		return false, nil
	}

	if err != nil {
		return false, fmt.Errorf("%w: %w", ErrQueryFailed, err)
	}

	return caughtUp, nil
}

// FindDelegations queries delegations based on the provided criteria
// Uses LIMIT n+1 technique for efficient pagination without separate count query.
func (f *DelegationsFinder) FindDelegations(
	ctx context.Context,
	criteria tezos.DelegationsCriteria,
) (*tezos.DelegationsPage, error) {
	query, args := NewDelegationsQuery().
		ForCriteria(criteria).
		Build()

	rows, err := f.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrQueryFailed, err)
	}
	defer rows.Close()

	dbDelegations, err := pgx.CollectRows(rows, pgx.RowToStructByName[dbrow.Delegation])
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrQueryFailed, err)
	}

	// Convert database rows to domain models
	delegations := make([]tezos.Delegation, 0, len(dbDelegations))
	for _, dbRow := range dbDelegations {
		delegation := tezos.Delegation{
			ID:        dbRow.ID,
			Timestamp: dbRow.Timestamp,
			Amount:    dbRow.Amount,
			Delegator: dbRow.Delegator,
			Level:     dbRow.Level,
		}
		delegations = append(delegations, delegation)
	}

	// Determine if there are more rows in the read direction using LIMIT n+1 technique
	overflowed := uint64(len(delegations)) > criteria.ItemsPerPage()
	if overflowed {
		// Remove the extra record we requested to detect "has more"
		delegations = delegations[:criteria.ItemsPerPage()]
	}

	// Seeking backward reads oldest-first (nearest the cursor first); pages are newest-first
	if criteria.SeeksBackward() {
		slices.Reverse(delegations)
	}

	return tezos.NewDelegationsPage(criteria, delegations, overflowed), nil
}
