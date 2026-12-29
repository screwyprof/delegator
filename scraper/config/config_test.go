package config_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/screwyprof/delegator/scraper/config"
)

// Settings that would make every TzKT request fail, or hammer it without pause, stop the scraper
// at startup. Not parallel: t.Setenv mutates process-wide environment.
func TestNew(t *testing.T) {
	t.Run("it accepts the defaults", func(t *testing.T) {
		assert.NotPanics(t, func() { config.New() })
	})

	for name, tc := range map[string]struct {
		key    string
		values []string
	}{
		"a chunk size TzKT serves": {"SCRAPER_CHUNK_SIZE", []string{"1", "10000"}},
		"a TzKT URL with a path or /": {"SCRAPER_TZKT_API_URL", []string{
			"http://localhost:5000/",
			"https://example.com/tzkt",
		}},
		"a positive poll interval": {"SCRAPER_POLL_INTERVAL", []string{"1s"}},
		"a positive HTTP timeout":  {"SCRAPER_HTTP_CLIENT_TIMEOUT", []string{"5s"}},
	} {
		t.Run("it accepts "+name, func(t *testing.T) {
			for _, value := range tc.values {
				t.Setenv(tc.key, value)
				assert.NotPanics(t, func() { config.New() }, value)
			}
		})
	}

	for name, tc := range map[string]struct {
		key    string
		values []string
	}{
		"a chunk size TzKT rejects": {"SCRAPER_CHUNK_SIZE", []string{"0", "10001"}},
		"a TzKT URL it can't request": {"SCRAPER_TZKT_API_URL", []string{
			"api.tzkt.io",
			"ftp://api.tzkt.io",
			"https://",
			"https://api.tzkt.io?x=1",
		}},
		"a poll interval without pause": {"SCRAPER_POLL_INTERVAL", []string{"0s", "-1s"}},
		"an HTTP client with no limit":  {"SCRAPER_HTTP_CLIENT_TIMEOUT", []string{"0s", "-1s"}},
	} {
		t.Run("it fails fast on "+name, func(t *testing.T) {
			for _, value := range tc.values {
				t.Setenv(tc.key, value)
				assert.Panics(t, func() { config.New() }, value)
			}
		})
	}
}
