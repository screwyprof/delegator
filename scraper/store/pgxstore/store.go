// Package pgxstore is the scraper's PostgreSQL store: it saves delegation batches and the
// checkpoint atomically.
package pgxstore

import (
	"context"
	"errors"
	"fmt"

	pgx "github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/screwyprof/delegator/scraper"
	"github.com/screwyprof/delegator/scraper/store/dbrow"
)

// Sentinel errors for store operations.
var (
	ErrTransactionFailed        = errors.New("transaction failed")
	ErrTempTableFailed          = errors.New("temporary table operation failed")
	ErrCopyFailed               = errors.New("bulk copy operation failed")
	ErrInsertFailed             = errors.New("insert operation failed")
	ErrCheckpointFailed         = errors.New("checkpoint update failed")
	ErrLastProcessedLevelFailed = errors.New("failed to get last processed level")
)

// Store implements scraper.Store interface using pgx.
type Store struct {
	pool *pgxpool.Pool
}

// New creates a PostgreSQL store over pool. The caller owns pool and closes it.
func New(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// LastProcessedLevel returns the level of the last block whose delegations are all stored (checkpoint).
func (s *Store) LastProcessedLevel(ctx context.Context) (int64, error) {
	var lastLevel int64

	err := s.pool.QueryRow(ctx, "SELECT last_level FROM scraper_checkpoint").Scan(&lastLevel)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}

	if err != nil {
		return 0, fmt.Errorf("%w: %w", ErrLastProcessedLevelFailed, err)
	}

	return lastLevel, nil
}

// SaveBatch saves a batch of delegations using pgx CopyFrom for maximum performance
// Uses a temporary table approach to handle duplicate detection efficiently.
func (s *Store) SaveBatch(ctx context.Context, delegations []scraper.Delegation) error {
	if len(delegations) == 0 {
		return nil
	}

	// Convert scraper.Delegation to [][]any format for pgx.CopyFromRows
	rows := dbrow.ScraperDelegationsToRows(delegations)

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrTransactionFailed, err)
	}
	defer func() { _ = tx.Rollback(ctx) }() // No-op if commit succeeds

	if err = s.createTempTable(ctx, tx); err != nil {
		return err
	}

	if err = s.bulkCopyToTemp(ctx, tx, rows); err != nil {
		return err
	}

	if err = s.insertFromTempToMain(ctx, tx); err != nil {
		return err
	}

	if err = s.updateCheckpoint(ctx, tx, delegations); err != nil {
		return err
	}

	if err = tx.Commit(ctx); err != nil {
		return fmt.Errorf("%w: %w", ErrTransactionFailed, err)
	}

	return nil
}

// MarkCaughtUp records when the whole history was first loaded; the web API's readiness reads it.
func (s *Store) MarkCaughtUp(ctx context.Context) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO scraper_checkpoint (single_row, last_level, caught_up_at) VALUES (TRUE, 0, now())
		ON CONFLICT (single_row) DO UPDATE SET caught_up_at = now()
		WHERE scraper_checkpoint.caught_up_at IS NULL
	`)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrCheckpointFailed, err)
	}

	return nil
}

// createTempTable creates a temporary table for bulk operations.
func (s *Store) createTempTable(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `
		CREATE TEMPORARY TABLE temp_delegations (
			id BIGINT,
			timestamp TIMESTAMP WITH TIME ZONE,
			amount BIGINT,
			delegator TEXT,
			level BIGINT,
			year INTEGER
		) ON COMMIT DROP
	`)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrTempTableFailed, err)
	}

	return nil
}

// bulkCopyToTemp performs bulk insert into temporary table using CopyFrom.
func (s *Store) bulkCopyToTemp(ctx context.Context, tx pgx.Tx, rows [][]any) error {
	_, err := tx.CopyFrom(
		ctx,
		pgx.Identifier{"temp_delegations"},
		[]string{"id", "timestamp", "amount", "delegator", "level", "year"},
		pgx.CopyFromRows(rows),
	)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrCopyFailed, err)
	}

	return nil
}

// insertFromTempToMain transfers data from temporary table to main table with conflict resolution.
func (s *Store) insertFromTempToMain(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO delegations (id, timestamp, amount, delegator, level, year)
		SELECT id, timestamp, amount, delegator, level, year
		FROM temp_delegations
		ON CONFLICT (level, id) DO NOTHING
	`)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrInsertFailed, err)
	}

	return nil
}

// updateCheckpoint updates the scraper checkpoint with the batch's last level.
func (s *Store) updateCheckpoint(ctx context.Context, tx pgx.Tx, delegations []scraper.Delegation) error {
	// Batches are whole blocks ordered by level
	checkpoint := delegations[len(delegations)-1].Level

	_, err := tx.Exec(ctx, `
		INSERT INTO scraper_checkpoint (single_row, last_level) VALUES (TRUE, $1) 
		ON CONFLICT (single_row) DO UPDATE SET last_level = $1
	`, checkpoint)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrCheckpointFailed, err)
	}

	return nil
}
