package config_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/screwyprof/delegator/migrator/config"
)

// The checkpoint used to be a TzKT id; one left in someone's environment must not be read as a block
// level. Not parallel: t.Setenv mutates process-wide environment.
func TestInitialCheckpoint(t *testing.T) {
	t.Run("it accepts a block level, or 0 for the full history", func(t *testing.T) {
		for _, value := range []string{"0", "9532510"} {
			t.Setenv("MIGRATOR_INITIAL_CHECKPOINT", value)
			assert.NotPanics(t, func() { config.New() }, value)
		}
	})

	t.Run("it fails fast on a TzKT id", func(t *testing.T) {
		for _, value := range []string{"1098907648", "1939557726552064"} {
			t.Setenv("MIGRATOR_INITIAL_CHECKPOINT", value)
			assert.Panics(t, func() { config.New() }, value)
		}
	})
}
