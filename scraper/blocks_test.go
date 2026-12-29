package scraper_test

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/screwyprof/delegator/pkg/tzkt"
	"github.com/screwyprof/delegator/scraper"
)

// The chain's newest blocks can still be replaced, and TzKT then gives their delegations new ids. The
// scraper waits until a block is final, so it stores what ended up on chain, once.
func TestServiceReadsOnlyFinalBlocks(t *testing.T) {
	t.Parallel()

	t.Run("it leaves the newest two blocks for later", func(t *testing.T) {
		t.Parallel()

		// Arrange
		chain := newFakeChain(t, 102, at(100, 1), at(101, 2), at(102, 3))
		store := &recordingStore{}

		// Act
		syncUntilCaughtUp(t, chain, store, 10)

		// Assert
		assert.Equal(t, []int64{1}, store.ids())
		assert.Equal(t, int64(100), store.level)

		// Act: two more blocks
		chain.set(104, at(100, 1), at(101, 2), at(102, 3))
		syncUntilCaughtUp(t, chain, store, 10)

		// Assert
		assert.Equal(t, []int64{1, 2, 3}, store.ids())
	})

	t.Run("it stores a delegation once when its block is replaced", func(t *testing.T) {
		t.Parallel()

		// Arrange: block 101 is the head
		chain := newFakeChain(t, 101, at(100, 1), at(101, 2), at(101, 3))
		store := &recordingStore{}
		syncUntilCaughtUp(t, chain, store, 10)

		// Act: 101 is replaced; one delegation gets a new id, the other moves to 102 under a used one
		chain.set(104, at(100, 1), at(101, 4), at(102, 3))
		syncUntilCaughtUp(t, chain, store, 10)

		// Assert
		assert.Equal(t, []int64{1, 4, 3}, store.ids())
	})
}

// TzKT's servers can be out of step. One that lags may still have a block that was replaced, so what is
// final depends on the server that sent the delegations.
func TestServiceIgnoresUnfinalBlocksOfALaggingServer(t *testing.T) {
	t.Parallel()

	// Arrange: one server is at 105
	chain := newFakeChain(t, 105, at(100, 1))
	store := &recordingStore{}
	syncUntilCaughtUp(t, chain, store, 10)

	// Act: the next answers come from one at 102, which has a 101 that was replaced
	chain.set(102, at(100, 1), at(101, 2))
	syncUntilCaughtUp(t, chain, store, 10)

	chain.set(106, at(100, 1), at(102, 2))
	syncUntilCaughtUp(t, chain, store, 10)

	// Assert
	assert.Equal(t, []int64{1, 2}, store.ids())
	assert.Equal(t, int64(102), store.level)
}

// The web API counts as ready once this is recorded, so it has to come after everything is stored, and a
// failure to record it is retried. A database that is replaced by an empty one while the scraper runs
// gets it too, when polling has filled it again.
func TestServiceRecordsACompleteLoad(t *testing.T) {
	t.Parallel()

	// Arrange
	chain := newFakeChain(t, 200, at(100, 1), at(101, 2), at(102, 3))
	store := &replacedStore{failMark: true, loaded: make(chan int, 2)}
	svc := scraper.NewService(chain.client(), store,
		scraper.WithChunkSize(1), scraper.WithPollInterval(time.Millisecond))

	// Act
	ctx, cancel := context.WithCancel(t.Context())
	events, done := svc.Start(ctx)
	failures := make(chan error, 1)
	closeSub := scraper.NewSubscriber(events,
		scraper.OnBackfillError(func(e scraper.BackfillError) { failures <- e.Err }))

	t.Cleanup(func() {
		cancel()
		<-done
		closeSub()
	})

	// Assert
	for _, phase := range []string{"backfill", "polling"} {
		select {
		case loaded := <-store.loaded:
			assert.Equal(t, 3, loaded, phase)
		case <-time.After(5 * time.Second):
			t.Fatalf("%s never recorded a complete load", phase)
		}
	}

	select {
	case err := <-failures:
		require.ErrorIs(t, err, scraper.ErrMarkCaughtUp)
	case <-time.After(5 * time.Second):
		t.Fatal("the failure to record it was not reported")
	}
}

// A mistyped starting level would otherwise look like having caught up.
func TestServiceReportsACheckpointBeyondTheChain(t *testing.T) {
	t.Parallel()

	svc := scraper.NewService(newFakeChain(t, 200, at(100, 1)).client(), &recordingStore{level: 201})

	require.ErrorIs(t, <-runBackfillExpectingError(t, svc), scraper.ErrCheckpointBeyondChain)
}

// A page can end in the middle of a block. The checkpoint is a level, so it may only move past blocks
// that are stored completely.
func TestServiceStoresWholeBlocks(t *testing.T) {
	t.Parallel()

	delegations := []tzkt.Delegation{
		at(100, 1), at(101, 2), at(101, 3), at(101, 4), at(102, 5), at(103, 6), at(103, 7), at(110, 8),
	}
	want := []int64{1, 2, 3, 4, 5, 6, 7, 8}

	// From one delegation per page (every block overflows it) to everything on one page; 0 is the default.
	for chunkSize := range uint64(10) {
		t.Run(strconv.FormatUint(chunkSize, 10)+" per page", func(t *testing.T) {
			t.Parallel()

			chain := newFakeChain(t, 1000, delegations...)
			store := &recordingStore{}

			syncUntilCaughtUp(t, chain, store, chunkSize)

			assert.Equal(t, want, store.ids())
			assert.Equal(t, int64(110), store.level)

			for _, batch := range store.batches {
				assert.Equal(t, countAt(delegations, batch[len(batch)-1].Level), countSaved(batch), "a block was split")
			}
		})
	}
}

// A block that doesn't fit the largest page can't be read whole: that is an error, not a gap.
func TestServiceReportsABlockItCannotReadWhole(t *testing.T) {
	t.Parallel()

	delegations := make([]tzkt.Delegation, tzkt.MaxLimit)
	for i := range delegations {
		delegations[i] = at(100, int64(i+1))
	}

	svc := scraper.NewService(newFakeChain(t, 1000, delegations...).client(), &recordingStore{},
		scraper.WithChunkSize(tzkt.MaxLimit))

	require.ErrorIs(t, <-runBackfillExpectingError(t, svc), scraper.ErrBlockTooLarge)
}

// TzKT has renumbered its ids more than once. Resuming by level neither fetches stored delegations
// again nor skips new ones.
func TestServiceSurvivesRenumberedIDs(t *testing.T) {
	t.Parallel()

	for name, shift := range map[string]int64{"up": 1000, "down": -50} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			chain := newFakeChain(t, 200, at(100, 101), at(101, 102))
			store := &recordingStore{}
			syncUntilCaughtUp(t, chain, store, 10)

			// Act: every id moves, and one delegation is new
			chain.set(200, at(100, 101+shift), at(101, 102+shift), at(102, 103+shift))
			syncUntilCaughtUp(t, chain, store, 10)

			// Assert
			assert.Equal(t, []int64{101, 102, 103 + shift}, store.ids())
		})
	}
}

// at is a delegation in block level with the given TzKT id.
func at(level, id int64) tzkt.Delegation {
	d := delegation(1)
	d.ID, d.Level = id, level

	return d
}

func countAt(delegations []tzkt.Delegation, level int64) int {
	n := 0

	for _, d := range delegations {
		if d.Level == level {
			n++
		}
	}

	return n
}

// countSaved is how many delegations of its last block a batch holds.
func countSaved(batch []scraper.Delegation) int {
	n := 0

	for _, d := range batch {
		if d.Level == batch[len(batch)-1].Level {
			n++
		}
	}

	return n
}

// syncUntilCaughtUp runs a new service over store until its backfill is done.
func syncUntilCaughtUp(t *testing.T, chain *fakeChain, store scraper.Store, chunkSize uint64) {
	t.Helper()

	<-runBackfillUntilComplete(t, scraper.NewService(chain.client(), store, scraper.WithChunkSize(chunkSize)))
}

// fakeChain is a TzKT that honours the filters the scraper relies on.
type fakeChain struct {
	url string

	mu          sync.Mutex
	head        int64
	delegations []tzkt.Delegation
}

func newFakeChain(t *testing.T, head int64, delegations ...tzkt.Delegation) *fakeChain {
	t.Helper()

	c := &fakeChain{}
	c.set(head, delegations...)

	server := httptest.NewServer(c)
	t.Cleanup(server.Close)
	c.url = server.URL

	return c
}

func (c *fakeChain) client() *tzkt.Client { return tzkt.NewClient(http.DefaultClient, c.url) }

// set replaces the whole chain; delegations must be in level order.
func (c *fakeChain) set(head int64, delegations ...tzkt.Delegation) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.head, c.delegations = head, delegations
}

func (c *fakeChain) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	defer c.mu.Unlock()

	w.Header().Set("Tzkt-Level", strconv.FormatInt(c.head, 10))

	query := r.URL.Query()
	after, _ := strconv.ParseInt(query.Get("level.gt"), 10, 64)

	upTo, err := strconv.ParseInt(query.Get("level.le"), 10, 64)
	if err != nil {
		upTo = math.MaxInt64
	}

	limit, _ := strconv.Atoi(query.Get("limit"))

	page := slices.DeleteFunc(slices.Clone(c.delegations), func(d tzkt.Delegation) bool {
		return d.Level <= after || d.Level > upTo
	})

	_ = json.NewEncoder(w).Encode(page[:min(limit, len(page))])
}

// recordingStore keeps every batch in memory.
type recordingStore struct {
	level   int64
	batches [][]scraper.Delegation
}

func (s *recordingStore) LastProcessedLevel(context.Context) (int64, error) { return s.level, nil }

func (s *recordingStore) SaveBatch(_ context.Context, batch []scraper.Delegation) error {
	s.batches = append(s.batches, batch)
	s.level = batch[len(batch)-1].Level

	return nil
}

func (s *recordingStore) MarkCaughtUp(context.Context) error { return nil }

func (s *recordingStore) ids() []int64 {
	var ids []int64

	for _, batch := range s.batches {
		for _, d := range batch {
			ids = append(ids, d.ID)
		}
	}

	return ids
}

var errStoreDown = errors.New("store down")

// replacedStore becomes an empty one each time a complete load has been recorded.
type replacedStore struct {
	recordingStore

	failMark bool     // fail the next MarkCaughtUp
	loaded   chan int // delegations stored each time it succeeds
}

func (s *replacedStore) MarkCaughtUp(context.Context) error {
	if s.failMark {
		s.failMark = false

		return errStoreDown
	}

	select {
	case s.loaded <- len(s.ids()):
	default: // the test has seen enough
	}

	s.recordingStore = recordingStore{}

	return nil
}
