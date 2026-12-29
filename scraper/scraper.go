// Package scraper backfills Tezos delegations from TzKT into a store and then polls for new
// ones, reporting progress as a stream of events.
package scraper

import (
	"context"
	"errors"
	"time"

	"github.com/screwyprof/delegator/pkg/tzkt"
)

// Sentinel errors for failure cases.
var (
	ErrCheckpointRetrieval   = errors.New("checkpoint retrieval failed")
	ErrAPIRequestFailed      = errors.New("API request failed")
	ErrMarkCaughtUp          = errors.New("recording the first complete load failed")
	ErrSaveBatchFailed       = errors.New("save batch failed")
	ErrBlockTooLarge         = errors.New("block has more delegations than one request returns")
	ErrCheckpointBeyondChain = errors.New("checkpoint is beyond the newest block")
)

// Default configuration values.
const (
	DefaultChunkSize    = uint64(10000)
	DefaultPollInterval = 10 * time.Second
)

// Client fetches delegations from the API
// ---------------------------------------.
type Client interface {
	GetDelegations(ctx context.Context, req tzkt.DelegationsRequest) (tzkt.DelegationsPage, error)
}

// Store provides persistence operations for delegation data.
type Store interface {
	// LastProcessedLevel returns the level of the last block whose delegations are all stored.
	LastProcessedLevel(ctx context.Context) (int64, error)
	// SaveBatch saves a batch of whole blocks, ordered by level, and moves the checkpoint to its last level.
	SaveBatch(ctx context.Context, delegations []Delegation) error
	// MarkCaughtUp records that the whole history has been loaded once. Later calls change nothing.
	MarkCaughtUp(ctx context.Context) error
}

// SyncResult contains the results of a sync batch operation.
type SyncResult struct {
	Count           int
	CheckpointLevel int64
}

// Clock abstracts time for production and testing
// ------------------------------------------------.
type Clock interface {
	After(d time.Duration) <-chan time.Time
	Now() time.Time
}

// Event is one of the events below, describing the service's progress. Subscribe with NewSubscriber.
type Event any

// BackfillDone reports the backfill has caught up with TzKT; polling starts next.
type BackfillDone struct {
	TotalProcessed int64
	Duration       time.Duration
}

// BackfillStarted reports the backfill beginning from CheckpointLevel, the last stored block.
type BackfillStarted struct {
	StartedAt       time.Time
	CheckpointLevel int64
}

// BackfillSyncCompleted reports one backfill batch stored, and the checkpoint it advanced to.
type BackfillSyncCompleted struct {
	Fetched         int
	CheckpointLevel int64
	ChunkSize       uint64
}

// BackfillError reports a failed backfill step; it is retried from the checkpoint after one poll
// interval, and polling starts only once the backfill has caught up.
type BackfillError struct {
	Err error
}

// PollingSyncCompleted reports one polling cycle, including cycles that found nothing new.
type PollingSyncCompleted struct {
	Fetched         int
	CheckpointLevel int64
	ChunkSize       uint64
}

// PollingStarted reports polling beginning, one cycle per Interval.
type PollingStarted struct {
	Interval time.Duration
}

// PollingShutdown reports polling stopped because the service's context was cancelled.
type PollingShutdown struct {
	Reason error // Why shutdown occurred (ctx.Err())
}

// PollingError reports a failed polling cycle; the service retries on the next interval.
type PollingError struct {
	Err error
}
