package handler_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/screwyprof/delegator/web/handler"
)

type fakeTracker struct {
	caughtUp bool
	err      error
}

func (f *fakeTracker) CaughtUp(ctx context.Context) (bool, error) {
	if _, bounded := ctx.Deadline(); !bounded {
		return false, context.DeadlineExceeded
	}

	return f.caughtUp, f.err
}

// Readiness turns on with the first complete load. A database that can't be asked doesn't turn it off:
// all copies share it, so a load balancer would be left with none.
func TestReady(t *testing.T) {
	t.Parallel()

	// Arrange
	tracker := &fakeTracker{}
	mux := http.NewServeMux()
	handler.NewReady(tracker).AddRoutes(mux)

	for _, step := range []struct {
		name     string
		caughtUp bool
		err      error
		want     int
	}{
		{name: "database down from the start", err: errDatabaseDown, want: http.StatusServiceUnavailable},
		{name: "first load running", want: http.StatusServiceUnavailable},
		{name: "loaded", caughtUp: true, want: http.StatusOK},
		{name: "database down", err: errDatabaseDown, want: http.StatusOK},
		{name: "new, empty database", want: http.StatusServiceUnavailable},
		{name: "new database down", err: errDatabaseDown, want: http.StatusServiceUnavailable},
	} {
		tracker.caughtUp, tracker.err = step.caughtUp, step.err

		// Act
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/readyz", nil))

		// Assert
		assert.Equal(t, step.want, rec.Code, step.name)
		assert.NotContains(t, rec.Body.String(), "10.0.0.5", "internal details must not leak")
	}
}
