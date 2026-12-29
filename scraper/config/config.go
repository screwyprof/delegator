// Package config loads the scraper's configuration from SCRAPER_* environment variables.
package config

import (
	"errors"
	"fmt"
	"net/url"
	"time"

	env "github.com/caarlos0/env/v11"
)

// ErrInvalidConfig reports a configuration value that parsed but can't be used.
var ErrInvalidConfig = errors.New("invalid configuration")

// maxChunkSize is the most delegations TzKT returns per request (tzkt.MaxLimit; config packages import
// nothing of ours). It answers a larger limit with 400.
const maxChunkSize = 10000

// Config holds all configuration loaded from environment variables.
type Config struct {
	ChunkSize         uint64        `env:"SCRAPER_CHUNK_SIZE"          envDefault:"10000"`
	PollInterval      time.Duration `env:"SCRAPER_POLL_INTERVAL"       envDefault:"10s"`
	DatabaseURL       string        `env:"SCRAPER_DATABASE_URL"        envDefault:"postgres://delegator:delegator@localhost:5432/delegator?sslmode=disable"` //nolint:lll // a struct tag can't be wrapped
	HTTPClientTimeout time.Duration `env:"SCRAPER_HTTP_CLIENT_TIMEOUT" envDefault:"30s"`
	TzktAPIURL        string        `env:"SCRAPER_TZKT_API_URL"        envDefault:"https://api.tzkt.io"`
	LogLevel          string        `env:"LOG_LEVEL"                   envDefault:"info"`
	LogHumanFriendly  bool          `env:"LOG_HUMAN_FRIENDLY"          envDefault:"false"`
}

// New loads all configuration from environment variables. Like env.Must, it panics on invalid
// configuration: these values would otherwise fail every request while the service keeps running.
func New() Config {
	cfg := env.Must(env.ParseAs[Config]())

	if err := cfg.validate(); err != nil {
		panic(err)
	}

	return cfg
}

func (c Config) validate() error {
	if c.ChunkSize < 1 || c.ChunkSize > maxChunkSize {
		return fmt.Errorf("%w: SCRAPER_CHUNK_SIZE must be between 1 and %d, got %d",
			ErrInvalidConfig, maxChunkSize, c.ChunkSize)
	}

	if c.PollInterval <= 0 {
		return fmt.Errorf("%w: SCRAPER_POLL_INTERVAL must be positive, got %s", ErrInvalidConfig, c.PollInterval)
	}

	if c.HTTPClientTimeout <= 0 {
		return fmt.Errorf("%w: SCRAPER_HTTP_CLIENT_TIMEOUT must be positive, got %s",
			ErrInvalidConfig, c.HTTPClientTimeout)
	}

	return validateAPIURL(c.TzktAPIURL)
}

// validateAPIURL requires an absolute http(s) URL that a path and query can be appended to.
func validateAPIURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("%w: SCRAPER_TZKT_API_URL: %w", ErrInvalidConfig, err)
	}

	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("%w: SCRAPER_TZKT_API_URL must be an absolute http(s) URL like https://api.tzkt.io, got %q",
			ErrInvalidConfig, raw)
	}

	return nil
}
