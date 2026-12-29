// Package config loads the migrator's configuration from MIGRATOR_* environment variables.
package config

import (
	"errors"
	"fmt"
	"time"

	"github.com/caarlos0/env/v11"
)

// ErrInvalidConfig reports a configuration value that parsed but can't be used.
var ErrInvalidConfig = errors.New("invalid configuration")

// maxLevel is far above any block level (about 200 years of blocks) and below every TzKT id, which is
// what MIGRATOR_INITIAL_CHECKPOINT used to be.
const maxLevel = 1_000_000_000

// Config holds configuration for the migrator service.
type Config struct {
	// Database configuration
	DatabaseURL string `env:"MIGRATOR_DATABASE_URL" envDefault:"postgres://delegator:delegator@localhost:5432/delegator?sslmode=disable"` //nolint:lll // a struct tag can't be wrapped

	// Migration configuration
	MigrationsDir string `env:"MIGRATOR_MIGRATIONS_DIR" envDefault:"migrator/migrations"`

	// InitialCheckpoint is the block level to start after; 0 loads the full history.
	InitialCheckpoint uint64 `env:"MIGRATOR_INITIAL_CHECKPOINT" envDefault:"0"`

	// Logging configuration
	LogLevel         string `env:"LOG_LEVEL"          envDefault:"info"`
	LogHumanFriendly bool   `env:"LOG_HUMAN_FRIENDLY" envDefault:"false"`

	// OperationTimeout bounds connecting to the database and the checkpoint step. Migrations are
	// bounded only by SIGINT/SIGTERM: their duration depends on the size of the table.
	OperationTimeout time.Duration `env:"MIGRATOR_OPERATION_TIMEOUT" envDefault:"30s"`
}

// New loads all configuration from environment variables. Like env.Must, it panics on invalid
// configuration, so an id left over from before the checkpoint was a level is refused before it is stored.
func New() Config {
	cfg := env.Must(env.ParseAs[Config]())

	if cfg.InitialCheckpoint > maxLevel {
		panic(fmt.Errorf("%w: MIGRATOR_INITIAL_CHECKPOINT must be a block level, not a TzKT id, got %d",
			ErrInvalidConfig, cfg.InitialCheckpoint))
	}

	return cfg
}
