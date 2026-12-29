package handler

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/screwyprof/delegator/pkg/httpkit"
	"github.com/screwyprof/delegator/web/api"
)

// ReadyRoute is the ServeMux pattern the readiness probe is registered under.
const ReadyRoute = http.MethodGet + " /readyz"

// readyTimeout keeps the probe well inside the one second Kubernetes allows by default: an answer that
// comes too late counts as not ready.
const readyTimeout = 500 * time.Millisecond

// ErrStillLoading means the history hasn't been loaded once yet, so answers would be incomplete.
var ErrStillLoading = errors.New("still loading the delegation history")

// LoadTracker reports whether the history has been loaded completely once.
type LoadTracker interface {
	CaughtUp(ctx context.Context) (bool, error)
}

// Ready serves GET /readyz: whether this copy's answers are good enough to send it traffic. That is
// from the first complete load on. Falling behind later doesn't undo it, as slightly old data beats
// none, and neither does a database that can't be asked: every copy shares it, so all of them would
// be taken out at once. Those are for /healthz to show.
type Ready struct {
	tracker LoadTracker
	last    atomic.Bool // the last answer the database gave
}

// NewReady creates the readiness probe over tracker.
func NewReady(tracker LoadTracker) *Ready {
	return &Ready{tracker: tracker}
}

// AddRoutes registers the readiness probe on m at ReadyRoute.
func (h *Ready) AddRoutes(m *http.ServeMux) {
	m.Handle(ReadyRoute, httpkit.HandlerFunc(h.Check))
}

// Check asks the database, and repeats its last answer if it can't.
func (h *Ready) Check(_ http.ResponseWriter, r *http.Request) http.HandlerFunc {
	ctx, cancel := context.WithTimeout(r.Context(), readyTimeout)
	defer cancel()

	caughtUp, err := h.tracker.CaughtUp(ctx)
	if err == nil {
		h.last.Store(caughtUp)
	}

	if !h.last.Load() {
		return httpkit.JSONError(api.ServiceUnavailable(errors.Join(ErrStillLoading, err)))
	}

	return httpkit.JSON(statusBody{Status: "ready"})
}
