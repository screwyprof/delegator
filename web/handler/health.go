package handler

import (
	"context"
	"net/http"
	"time"

	"github.com/screwyprof/delegator/pkg/httpkit"
	"github.com/screwyprof/delegator/web/api"
)

// HealthRoute is the ServeMux pattern the health check is registered under.
const HealthRoute = http.MethodGet + " /healthz"

// healthTimeout bounds the database ping, so a hung database reads as unhealthy rather than
// hanging the check.
const healthTimeout = 2 * time.Second

// Pinger reports whether a dependency can do its job; *pgxstore.DelegationsFinder is one.
type Pinger interface {
	Ping(ctx context.Context) error
}

// statusBody is what the health check and the readiness probe answer on success.
type statusBody struct {
	Status string `json:"status"`
}

// Health serves GET /healthz: 200 while delegations can be read, 503 while they can't. It is for people
// and alerts to see that something is wrong. It is no liveness probe, as restarting this service can't
// repair the database, and no readiness probe, which is Ready.
type Health struct {
	db Pinger
}

// NewHealth creates the health check for db.
func NewHealth(db Pinger) *Health {
	return &Health{db: db}
}

// AddRoutes registers the health check on m at HealthRoute.
func (h *Health) AddRoutes(m *http.ServeMux) {
	m.Handle(HealthRoute, httpkit.HandlerFunc(h.Check))
}

// Check pings the store. The cause of a failure is logged by the middleware, never sent.
func (h *Health) Check(_ http.ResponseWriter, r *http.Request) http.HandlerFunc {
	ctx, cancel := context.WithTimeout(r.Context(), healthTimeout)
	defer cancel()

	if err := h.db.Ping(ctx); err != nil {
		return httpkit.JSONError(api.ServiceUnavailable(err))
	}

	return httpkit.JSON(statusBody{Status: "ok"})
}
