// Package testcfg holds settings used only by the scraper's tests (TEST_*, SCRAPER_TEST_*)
// that have no production equivalent.
package testcfg

import (
	"errors"
	"fmt"
	"time"

	"github.com/caarlos0/env/v11"
)

// Config holds the scraper acceptance test settings with no production equivalent.
// Everything else the test needs (chunk size, poll interval, HTTP timeout, TzKT URL)
// comes straight from scraper/config.New() — the test doesn't need different values for
// those, so there's nothing to redefine.
type Config struct {
	// ShutdownTimeout is how long the test waits for a clean shutdown.
	ShutdownTimeout time.Duration `env:"SCRAPER_TEST_SHUTDOWN_TIMEOUT" envDefault:"10s"`

	// Checkpoint is the shared "demo checkpoint" — a block level, not a database
	// concern — kept here (Tezos/scraper domain data) rather than in migrator/migratortest
	// (a generic pgtestdb helper with no reason to know about Tezos). It mirrors env.demo's
	// MIGRATOR_INITIAL_CHECKPOINT, kept independently so both scraper's own acceptance test
	// and web/internal/seedtestdb stay fast without requiring env.demo to be sourced.
	Checkpoint int64 `env:"TEST_CHECKPOINT" envDefault:"9532510"`
}

// ErrInvalidConfig reports a configuration value that parsed but can't be used.
var ErrInvalidConfig = errors.New("invalid configuration")

// maxLevel is above any block level and below every TzKT delegation id, which TEST_CHECKPOINT used to be.
const maxLevel = 1_000_000_000

// New loads test configuration from environment variables. It panics on a TEST_CHECKPOINT left over
// from when that was a TzKT id, which would otherwise fail the tests without naming the variable.
func New() Config {
	cfg := env.Must(env.ParseAs[Config]())

	if cfg.Checkpoint > maxLevel {
		panic(fmt.Errorf("%w: TEST_CHECKPOINT must be a block level, not a TzKT id, got %d",
			ErrInvalidConfig, cfg.Checkpoint))
	}

	return cfg
}
