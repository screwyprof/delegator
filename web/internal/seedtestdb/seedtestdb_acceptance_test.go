//go:build acceptance

package seedtestdb_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/stdlib"
	"github.com/peterldowns/pgtestdb"
	"github.com/stretchr/testify/require"

	"github.com/screwyprof/delegator/migrator"
	"github.com/screwyprof/delegator/migrator/migratortest"
	"github.com/screwyprof/delegator/scraper/config"
	"github.com/screwyprof/delegator/web/internal/seedtestdb"
)

// pgtestdb keeps a database whose migration succeeded as the template for every later run, so
// seeding cut short by a slow TzKT must be an error, not an empty template.
func TestSeedingThatTimesOutFails(t *testing.T) {
	t.Parallel()

	const migrationsDir = "../../../migrator/migrations"

	// Arrange: a TzKT that never answers
	tzkt := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	t.Cleanup(tzkt.Close)

	pool := migratortest.CreateTestDatabase(t, migrator.NewSchemaMigrator(migrationsDir))
	t.Cleanup(pool.Close)

	db := stdlib.OpenDBFromPool(pool)

	t.Cleanup(func() { _ = db.Close() })

	conn := pool.Config().ConnConfig
	conf := pgtestdb.Config{
		DriverName: "pgx",
		User:       conn.User,
		Password:   conn.Password,
		Host:       conn.Host,
		Port:       strconv.Itoa(int(conn.Port)),
		Database:   conn.Database,
		Options:    "sslmode=disable",
	}

	cfg := config.New()
	cfg.TzktAPIURL = tzkt.URL

	seeded := seedtestdb.NewSeededMigrator(migrationsDir, 1, cfg, time.Second)

	// Act
	err := seeded.Migrate(t.Context(), db, conf)

	// Assert
	require.ErrorIs(t, err, seedtestdb.ErrSeedingUnfinished)
	require.ErrorIs(t, err, context.DeadlineExceeded)
}
