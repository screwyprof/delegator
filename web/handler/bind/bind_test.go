package bind_test

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/screwyprof/delegator/web/api"
	"github.com/screwyprof/delegator/web/handler/bind"
	"github.com/screwyprof/delegator/web/tezos"
)

// Cursor tokens round-trip a delegation's position exactly and reject anything they didn't
// produce: malformed input, an unknown version, another year's token, an out-of-range time.
func TestCursorToken(t *testing.T) {
	t.Parallel()

	cursor := tezos.Cursor{Timestamp: time.Date(2025, 1, 15, 10, 0, 5, 123456000, time.UTC), ID: 1939557726552064}

	t.Run("it round-trips a position at microsecond precision", func(t *testing.T) {
		t.Parallel()

		for _, year := range []uint64{0, 2025} {
			// Act
			decoded, err := bind.DecodeCursor(bind.EncodeCursor(cursor, year), year)

			// Assert
			require.NoError(t, err, "year %d", year)
			assert.True(
				t,
				cursor.Timestamp.Equal(decoded.Timestamp),
				"timestamp %s != %s",
				cursor.Timestamp,
				decoded.Timestamp,
			)
			assert.Equal(t, cursor.ID, decoded.ID)
		}
	})

	t.Run("it produces URL-safe tokens", func(t *testing.T) {
		t.Parallel()

		assert.Regexp(t, `^[A-Za-z0-9_-]+$`, bind.EncodeCursor(cursor, 2025))
	})

	t.Run("it rejects a token issued under a different year filter", func(t *testing.T) {
		t.Parallel()

		token := bind.EncodeCursor(cursor, 2025)

		for _, year := range []uint64{0, 2024} {
			_, err := bind.DecodeCursor(token, year)
			assert.ErrorIs(t, err, bind.ErrInvalidCursor, "replayed with year=%d", year)
		}
	})

	t.Run("it rejects malformed tokens", func(t *testing.T) {
		t.Parallel()

		encode := func(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }
		for name, token := range map[string]string{
			"empty":            "",
			"not base64":       "!!!",
			"unknown version":  encode("v1:0:1736935205000000:5"),
			"missing fields":   encode("v2:0:1736935205000000"),
			"extra fields":     encode("v2:0:1736935205000000:5:6"),
			"non-numeric year": encode("v2:y:1736935205000000:5"),
			"non-numeric time": encode("v2:0:soon:5"),
			"non-numeric id":   encode("v2:0:1736935205000000:five"),
			"time before 0001": encode("v2:0:-9223372036854775808:5"),
			"time after 9999":  encode("v2:0:9223372036854775807:5"),
		} {
			_, err := bind.DecodeCursor(token, 0)
			assert.ErrorIs(t, err, bind.ErrInvalidCursor, name)
		}
	})
}

// A query string that doesn't parse is an error: ignoring the broken part would drop a filter or
// cursor and answer with a page the client didn't ask for.
func TestGetDelegationsRequest(t *testing.T) {
	t.Parallel()

	bindQuery := func(query string) (api.DelegationsRequest, error) {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/xtz/delegations", nil)
		r.URL.RawQuery = query

		return bind.GetDelegationsRequest(r)
	}

	t.Run("it reads every parameter", func(t *testing.T) {
		t.Parallel()

		req, err := bindQuery("year=2024&page=2&per_page=10&after=a&before=b")

		require.NoError(t, err)
		assert.Equal(t, api.DelegationsRequest{Year: 2024, Page: 2, PerPage: 10, After: "a", Before: "b"}, req)
	})

	t.Run("it rejects a malformed query string", func(t *testing.T) {
		t.Parallel()

		for _, query := range []string{"year=2024;per_page=10", "year=2024%", "after=token%zz"} {
			_, err := bindQuery(query)
			assert.ErrorIs(t, err, bind.ErrInvalidQuery, query)
		}
	})
}

// Timestamps are sent in UTC whatever zone the process runs in: pgx returns them in local time,
// where a delegation can even fall in a different year than the one filtered by.
func TestGetDelegationsResponseTimestampIsUTC(t *testing.T) {
	t.Parallel()

	// Arrange: 2024-12-31T23:30:00Z, as read in a zone ahead of UTC
	berlin := time.FixedZone("CET", 3600)
	delegation := tezos.Delegation{Timestamp: time.Date(2025, 1, 1, 0, 30, 0, 0, berlin)}

	// Act
	resp := bind.GetDelegationsResponse([]tezos.Delegation{delegation})

	// Assert
	assert.Equal(t, "2024-12-31T23:30:00Z", resp.Data[0].Timestamp)
}

// Only the cursor parameters a request actually carries become criteria options, each bound to
// the request's year filter.
func TestCursorOptions(t *testing.T) {
	t.Parallel()

	cursor := tezos.Cursor{Timestamp: time.Date(2025, 1, 15, 10, 0, 5, 0, time.UTC), ID: 7}
	token := bind.EncodeCursor(cursor, 2025)

	criteriaFor := func(t *testing.T, req api.DelegationsRequest) tezos.DelegationsCriteria {
		t.Helper()

		opts, err := bind.CursorOptions(req)
		require.NoError(t, err)

		criteria, err := tezos.NewDelegationsCriteria(req.Year, req.Page, req.PerPage, opts...)
		require.NoError(t, err)

		return criteria
	}

	t.Run("it adds no options when neither cursor is given", func(t *testing.T) {
		t.Parallel()

		opts, err := bind.CursorOptions(api.DelegationsRequest{Year: 2025})

		require.NoError(t, err)
		assert.Empty(t, opts)
	})

	t.Run("it decodes an after cursor", func(t *testing.T) {
		t.Parallel()

		criteria := criteriaFor(t, api.DelegationsRequest{Year: 2025, After: token})

		require.NotNil(t, criteria.After)
		assert.Equal(t, cursor.ID, criteria.After.ID)
		assert.Nil(t, criteria.Before)
	})

	t.Run("it decodes a before cursor", func(t *testing.T) {
		t.Parallel()

		criteria := criteriaFor(t, api.DelegationsRequest{Year: 2025, Before: token})

		require.NotNil(t, criteria.Before)
		assert.Equal(t, cursor.ID, criteria.Before.ID)
		assert.Nil(t, criteria.After)
	})

	t.Run("it rejects an invalid cursor", func(t *testing.T) {
		t.Parallel()

		for name, req := range map[string]api.DelegationsRequest{
			"malformed after":        {After: "!!!"},
			"malformed before":       {Before: "!!!"},
			"after for another year": {Year: 2024, After: token},
		} {
			_, err := bind.CursorOptions(req)
			assert.ErrorIs(t, err, bind.ErrInvalidCursor, name)
		}
	})
}
