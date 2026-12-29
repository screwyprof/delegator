package handler_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/screwyprof/delegator/web/handler"
	"github.com/screwyprof/delegator/web/tezos"
)

// finderFunc adapts a function to tezos.DelegationsFinder.
type finderFunc func(context.Context, tezos.DelegationsCriteria) (*tezos.DelegationsPage, error)

func (f finderFunc) FindDelegations(
	ctx context.Context,
	criteria tezos.DelegationsCriteria,
) (*tezos.DelegationsPage, error) {
	return f(ctx, criteria)
}

// A query blocked in the database must not hold its connection, or the service's shutdown, forever.
func TestGetDelegationsBoundsTheQuery(t *testing.T) {
	t.Parallel()

	// Arrange
	var (
		deadline time.Time
		bounded  bool
	)

	finder := finderFunc(func(ctx context.Context, _ tezos.DelegationsCriteria) (*tezos.DelegationsPage, error) {
		deadline, bounded = ctx.Deadline()

		return nil, context.DeadlineExceeded
	})

	mux := http.NewServeMux()
	handler.NewTezosGetDelegations(finder).AddRoutes(mux)

	rec := httptest.NewRecorder()

	// Act
	mux.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/xtz/delegations", nil))

	// Assert
	assert.True(t, bounded, "the query needs a deadline")
	assert.WithinDuration(t, time.Now(), deadline, 10*time.Second)
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
}
