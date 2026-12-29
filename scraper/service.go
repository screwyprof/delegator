package scraper

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/screwyprof/delegator/pkg/clock"
	"github.com/screwyprof/delegator/pkg/tzkt"
)

// finalityDepth is how many blocks must follow a block before it is final. Tezos can still replace the
// newest two, and TzKT then gives their delegations new ids, so reading them would store copies of
// delegations that moved and miss others.
const finalityDepth = 2

// Option configures the Service
// ------------------------------------------------.
type Option func(*Service)

// WithClock injects a custom Clock (e.g., for testing).
func WithClock(c Clock) Option {
	return func(s *Service) { s.clock = c }
}

// WithPollInterval sets the polling interval.
func WithPollInterval(d time.Duration) Option {
	return func(s *Service) { s.pollInterval = d }
}

// WithChunkSize sets the number of records per batch; 0 keeps the default.
func WithChunkSize(n uint64) Option {
	return func(s *Service) {
		if n > 0 {
			s.chunkSize = n
		}
	}
}

// Service implements two-phase scraping: backfill then live polling
// -----------------------------------------------------------------.
type Service struct {
	api          Client
	store        Store
	clock        Clock
	pollInterval time.Duration
	chunkSize    uint64
	events       chan Event
}

// NewService constructs a Service with required dependencies and options
// ---------------------------------------------------------------------
// By default, it uses a real clock, 10s poll interval, and 500 chunk size.
func NewService(api Client, store Store, opts ...Option) *Service {
	s := &Service{
		api:          api,
		store:        store,
		clock:        clock.SystemClock{},
		pollInterval: DefaultPollInterval,
		chunkSize:    DefaultChunkSize,
		events:       make(chan Event, 10),
	}
	for _, opt := range opts {
		opt(s)
	}

	return s
}

// Start launches the scraper and returns the events channel and done channel.
//
// Shutdown pattern:
//  1. Cancel context to request shutdown: cancel()
//  2. Service stops producing events and closes events channel
//  3. Wait for complete shutdown: <-done
//
// Example:
//
//	events, done := service.Start(ctx)
//	defer func() {
//	  cancel()    // 1. Request shutdown
//	  <-done      // 2. Wait for complete shutdown
//	}()
//
// The context signals when to stop, the done channel confirms when stopped.
func (s *Service) Start(ctx context.Context) (<-chan Event, <-chan struct{}) {
	done := make(chan struct{})

	go func() {
		// Deferred calls run in reverse: events closes first, so by the time done closes, every
		// event has been sent and a subscriber can finish draining them.
		defer close(done)
		defer close(s.events)

		s.run(ctx)
	}()

	return s.events, done
}

// run backfills up to the newest delegation, then polls for new ones until ctx is cancelled.
// Neither phase gives up on an error: each is reported and retried after one poll interval,
// resuming from the checkpoint, so the service only stops when ctx is cancelled.
func (s *Service) run(ctx context.Context) {
	if !s.backfill(ctx) {
		return
	}

	s.poll(ctx)
}

// backfill syncs batch after batch until one comes back empty, reporting progress as events.
// A failed step is reported as a BackfillError and retried; it returns false only when ctx is
// cancelled, which is a shutdown rather than an error and so is not reported as one.
func (s *Service) backfill(ctx context.Context) bool {
	start := s.clock.Now()

	startingLevel, ok := s.startingCheckpoint(ctx)
	if !ok {
		return false
	}

	s.events <- BackfillStarted{
		StartedAt:       start,
		CheckpointLevel: startingLevel,
	}

	var total int64

	for {
		result, err := s.syncBatch(ctx, s.chunkSize)
		if err != nil {
			if !s.reportAndWait(ctx, BackfillError{Err: err}) {
				return false
			}

			continue
		}

		if result.Count == 0 {
			break
		}

		total += int64(result.Count)

		s.events <- BackfillSyncCompleted{
			Fetched:         result.Count,
			CheckpointLevel: result.CheckpointLevel,
			ChunkSize:       s.chunkSize,
		}
	}

	s.events <- BackfillDone{
		TotalProcessed: total,
		Duration:       s.clock.Now().Sub(start),
	}

	return true
}

// startingCheckpoint reads the checkpoint the backfill starts from, retrying failures like any
// other backfill step. It reports false only when ctx is cancelled.
func (s *Service) startingCheckpoint(ctx context.Context) (int64, bool) {
	for {
		level, err := s.store.LastProcessedLevel(ctx)
		if err == nil {
			return level, true
		}

		if !s.reportAndWait(ctx, BackfillError{Err: fmt.Errorf("%w: %w", ErrCheckpointRetrieval, err)}) {
			return 0, false
		}
	}
}

// reportAndWait emits event for a failed step, then waits one poll interval before the caller
// retries. It reports false, emitting nothing, if ctx is cancelled: an error caused by shutdown
// is not a failure.
func (s *Service) reportAndWait(ctx context.Context, event Event) bool {
	if ctx.Err() != nil {
		return false
	}

	s.events <- event

	select {
	case <-ctx.Done():
		return false
	case <-s.clock.After(s.pollInterval):
		return true
	}
}

// poll syncs one batch per interval until ctx is cancelled. A failed cycle is reported and
// retried on the next tick rather than ending the service.
func (s *Service) poll(ctx context.Context) {
	s.events <- PollingStarted{Interval: s.pollInterval}

	for {
		select {
		case <-ctx.Done():
			s.events <- PollingShutdown{Reason: ctx.Err()}

			return
		case <-s.clock.After(s.pollInterval):
			result, err := s.syncBatch(ctx, s.chunkSize)
			if err != nil {
				// A cycle cut off by shutdown isn't a failure; the next loop sees ctx.Done.
				if ctx.Err() == nil {
					s.events <- PollingError{Err: err}
				}

				continue
			}

			// Always emit polling sync completed event
			s.events <- PollingSyncCompleted{
				Fetched:         result.Count,
				CheckpointLevel: result.CheckpointLevel,
				ChunkSize:       s.chunkSize,
			}
		}
	}
}

// syncBatch fetches the next batch of final blocks and saves it atomically. An empty one means the store
// has caught up, which it records.
func (s *Service) syncBatch(ctx context.Context, chunkSize uint64) (SyncResult, error) {
	// respect cancellation
	select {
	case <-ctx.Done():
		return SyncResult{}, ctx.Err()
	default:
	}

	checkpoint, err := s.store.LastProcessedLevel(ctx)
	if err != nil {
		return SyncResult{}, fmt.Errorf("%w: %w", ErrCheckpointRetrieval, err)
	}

	batch, err := s.nextBlocks(ctx, checkpoint, chunkSize)
	if err != nil {
		return SyncResult{}, err
	}

	if len(batch) == 0 {
		// Polling records it too: the database may have been replaced by an empty one since the backfill.
		if err := s.store.MarkCaughtUp(ctx); err != nil {
			return SyncResult{}, fmt.Errorf("%w: %w", ErrMarkCaughtUp, err)
		}

		return SyncResult{Count: 0, CheckpointLevel: checkpoint}, nil
	}

	// save batch; store updates checkpoint internally
	if err := s.store.SaveBatch(ctx, convertTzktDelegations(batch)); err != nil {
		return SyncResult{}, fmt.Errorf("%w: %w", ErrSaveBatchFailed, err)
	}

	return SyncResult{
		Count:           len(batch),
		CheckpointLevel: batch[len(batch)-1].Level,
	}, nil
}

// nextBlocks returns the next delegations after level after, always whole, final blocks: the checkpoint
// moves past the last one returned, so a partial block would lose its remainder.
func (s *Service) nextBlocks(ctx context.Context, after int64, limit uint64) ([]tzkt.Delegation, error) {
	page, err := s.fetch(ctx, tzkt.DelegationsRequest{Limit: limit, LevelGreaterThan: &after})
	if err != nil {
		return nil, err
	}

	final := finalBlocks(page)

	// Only the last block of a full page can be cut off, and here that isn't part of the result.
	if uint64(len(page.Delegations)) < limit || len(final) < len(page.Delegations) {
		return final, nil
	}

	// Leave the last block, which may continue on the next page, for the next batch.
	lastLevel := final[len(final)-1].Level
	whole := slices.IndexFunc(final, func(d tzkt.Delegation) bool { return d.Level == lastLevel })

	if whole > 0 {
		return final[:whole], nil
	}

	// One block fills the page: fetch just that block, with the largest page TzKT serves.
	page, err = s.fetch(ctx, tzkt.DelegationsRequest{
		Limit:            tzkt.MaxLimit,
		LevelGreaterThan: &after,
		LevelAtMost:      &lastLevel,
	})
	if err != nil {
		return nil, err
	}

	if len(page.Delegations) >= tzkt.MaxLimit {
		return nil, fmt.Errorf("%w: level %d", ErrBlockTooLarge, lastLevel)
	}

	return finalBlocks(page), nil
}

// fetch requests one page of delegations. A checkpoint past the server's newest block is an error: it
// would otherwise look like having caught up, for years if the checkpoint was mistyped.
func (s *Service) fetch(ctx context.Context, req tzkt.DelegationsRequest) (tzkt.DelegationsPage, error) {
	page, err := s.api.GetDelegations(ctx, req)
	if err != nil {
		return tzkt.DelegationsPage{}, fmt.Errorf("%w: %w", ErrAPIRequestFailed, err)
	}

	if *req.LevelGreaterThan > page.HeadLevel {
		return tzkt.DelegationsPage{}, fmt.Errorf("%w: checkpoint %d, newest block %d",
			ErrCheckpointBeyondChain, *req.LevelGreaterThan, page.HeadLevel)
	}

	return page, nil
}

// finalBlocks is page without the blocks Tezos could still replace, going by the server that sent it.
func finalBlocks(page tzkt.DelegationsPage) []tzkt.Delegation {
	for i, d := range page.Delegations {
		if d.Level > page.HeadLevel-finalityDepth {
			return page.Delegations[:i]
		}
	}

	return page.Delegations
}

// convertTzktDelegations converts API delegations to domain delegations.
func convertTzktDelegations(tzktDelegations []tzkt.Delegation) []Delegation {
	delegations := make([]Delegation, len(tzktDelegations))

	for i, tzktDel := range tzktDelegations {
		delegations[i] = Delegation{
			ID:        tzktDel.ID,
			Level:     tzktDel.Level,
			Timestamp: tzktDel.Timestamp,
			Delegator: tzktDel.Sender.Address,
			Amount:    tzktDel.Amount,
		}
	}

	return delegations
}
